package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

type jobRepo struct{ db sqlExecutor }

func (r *jobRepo) Create(ctx context.Context, j *domain.Job) error {
	payload, err := marshalMetadata(j.Payload)
	if err != nil {
		return fmt.Errorf("marshal job payload: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO jobs (
			id, job_type, idempotency_key, status, payload_json,
			attempt_count, max_attempts, available_at, locked_at,
			last_error, worker_id, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.ID.String(), j.JobType, j.IdempotencyKey, string(j.Status), payload,
		j.AttemptCount, j.MaxAttempts, j.AvailableAt.UTC().Format(timeRFC3339Nano),
		fmtTime(j.LockedAt), j.LastError, "", nowISO(), nowISO(),
	)
	if err != nil {
		return fmt.Errorf("insert job: %w", err)
	}
	return nil
}

func (r *jobRepo) Get(ctx context.Context, id domain.ID) (*domain.Job, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, job_type, idempotency_key, status, payload_json,
			attempt_count, max_attempts, available_at, locked_at,
			last_error, worker_id, created_at, updated_at
		FROM jobs WHERE id = ?`, id.String())
	return scanJob(row)
}

// Claim atomically dequeues the next available job. Pending and retrying jobs
// become claimable at available_at; processing jobs are recoverable after
// lease expiry. An expired final-attempt lease is terminally failed instead
// of remaining stuck in processing forever.
func (r *jobRepo) Claim(ctx context.Context, workerID string, until time.Time) (*domain.Job, error) {
	if db, ok := r.db.(*sql.DB); ok {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil { return nil, fmt.Errorf("begin job claim transaction: %w", err) }
		job, err := (&jobRepo{db: tx}).claimAt(ctx, workerID, until, time.Now().UTC())
		if err != nil {
			var notFound *storage.ErrNotFound
			if !errors.As(err, &notFound) { _ = tx.Rollback(); return nil, err }
			// Even when no job is claimable, commit terminal lease-expiry
			// transitions performed before the claim query.
			if commitErr := tx.Commit(); commitErr != nil { return nil, fmt.Errorf("commit expired lease transitions: %w", commitErr) }
			return nil, err
		}
		if err := tx.Commit(); err != nil { return nil, fmt.Errorf("commit job claim transaction: %w", err) }
		return job, nil
	}
	return r.claimAt(ctx, workerID, until, time.Now().UTC())
}

// claimAt separates the clock from the SQL transition so timestamp ordering can
// be tested deterministically (RFC3339Nano omits trailing zeroes).
func (r *jobRepo) claimAt(ctx context.Context, workerID string, until, nowTime time.Time) (*domain.Job, error) {
	now := nowTime.UTC().Format(timeRFC3339Nano)
	leaseUntil := until.UTC().Format(timeRFC3339Nano)

	if _, err := r.db.ExecContext(ctx, `
		UPDATE events SET processing_status = 'failed'
		WHERE id IN (
			SELECT json_extract(payload_json, '$.event_id') FROM jobs
			WHERE status = 'processing' AND locked_at IS NOT NULL
			  AND julianday(locked_at) <= julianday(?) AND attempt_count >= max_attempts
			  AND json_extract(payload_json, '$.event_id') IS NOT NULL
		)
	`, now); err != nil { return nil, fmt.Errorf("fail events with exhausted expired leases: %w", err) }

	if _, err := r.db.ExecContext(ctx, `
		UPDATE jobs
		SET status = 'failed',
			payload_json = '{}',
			last_error = CASE
				WHEN last_error = '' THEN 'worker lease expired after final attempt'
				ELSE last_error || '; worker lease expired after final attempt'
			END,
			worker_id = '',
			locked_at = NULL,
			updated_at = ?
		WHERE status = 'processing'
		  AND locked_at IS NOT NULL
		  AND julianday(locked_at) <= julianday(?)
		  AND attempt_count >= max_attempts
	`, now, now); err != nil {
		return nil, fmt.Errorf("fail jobs with exhausted expired leases: %w", err)
	}

	row := r.db.QueryRowContext(ctx, `
		UPDATE jobs
		SET status = 'processing',
			worker_id = ?,
			locked_at = ?,
			attempt_count = attempt_count + 1,
			updated_at = ?
		WHERE id = (
			SELECT id FROM jobs
			WHERE (
				(status IN ('pending', 'retrying') AND julianday(available_at) <= julianday(?))
				OR
				(status = 'processing' AND locked_at IS NOT NULL AND julianday(locked_at) <= julianday(?) AND attempt_count < max_attempts)
			)
			ORDER BY
				CASE WHEN status = 'processing' THEN julianday(locked_at) ELSE julianday(available_at) END ASC,
				created_at ASC
			LIMIT 1
		)
		RETURNING id, job_type, idempotency_key, status, payload_json,
			attempt_count, max_attempts, available_at, locked_at,
			last_error, worker_id, created_at, updated_at
	`, workerID, leaseUntil, now, now, now)
	return scanJob(row)
}

func (r *jobRepo) RenewLease(ctx context.Context, id domain.ID, workerID string, until time.Time) error {
	now := time.Now().UTC().Format(timeRFC3339Nano)
	res, err := r.db.ExecContext(ctx, `
		UPDATE jobs
		SET locked_at = ?, updated_at = ?
		WHERE id = ? AND status = 'processing' AND worker_id = ?
		  AND locked_at IS NOT NULL AND julianday(locked_at) > julianday(?)
	`, until.UTC().Format(timeRFC3339Nano), now, id.String(), workerID, now)
	if err != nil {
		return fmt.Errorf("renew job lease: %w", err)
	}
	return requireLeaseOwner(res, id, workerID)
}

func (r *jobRepo) Complete(ctx context.Context, id domain.ID, workerID string) error {
	now := time.Now().UTC().Format(timeRFC3339Nano)
	res, err := r.db.ExecContext(ctx, `
		UPDATE jobs
		SET status = 'succeeded', payload_json = '{}', locked_at = NULL, worker_id = '', updated_at = ?
		WHERE id = ? AND status = 'processing' AND worker_id = ?
		  AND locked_at IS NOT NULL AND julianday(locked_at) > julianday(?)
	`, now, id.String(), workerID, now)
	if err != nil {
		return fmt.Errorf("complete job: %w", err)
	}
	return requireLeaseOwner(res, id, workerID)
}

func (r *jobRepo) Fail(ctx context.Context, id domain.ID, workerID, errMsg string, retryAt time.Time, terminal bool) error {
	status := string(domain.JobRetrying)
	if terminal {
		status = string(domain.JobFailed)
	}
	now := time.Now().UTC().Format(timeRFC3339Nano)
	availableAt := now
	if !terminal && !retryAt.IsZero() {
		availableAt = retryAt.UTC().Format(timeRFC3339Nano)
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE jobs
		SET status = ?, last_error = ?, available_at = ?,
			payload_json = CASE WHEN ? THEN '{}' ELSE payload_json END,
			locked_at = NULL, worker_id = '', updated_at = ?
		WHERE id = ? AND status = 'processing' AND worker_id = ?
		  AND locked_at IS NOT NULL AND julianday(locked_at) > julianday(?)
	`, status, errMsg, availableAt, terminal, now, id.String(), workerID, now)
	if err != nil {
		return fmt.Errorf("fail job: %w", err)
	}
	return requireLeaseOwner(res, id, workerID)
}

func requireLeaseOwner(res sql.Result, id domain.ID, workerID string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read job lease update result: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: job %s is not actively leased by worker %q", storage.ErrLeaseLost, id, workerID)
	}
	return nil
}

func scanJob(row *sql.Row) (*domain.Job, error) {
	var j domain.Job
	var id, status string
	var payloadJSON []byte
	var availableAt, createdAt, updatedAt string
	var lockedAt sql.NullString

	err := row.Scan(
		&id, &j.JobType, &j.IdempotencyKey, &status, &payloadJSON,
		&j.AttemptCount, &j.MaxAttempts, &availableAt, &lockedAt,
		&j.LastError, &j.WorkerID, &createdAt, &updatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("job")
		}
		return nil, fmt.Errorf("scan job: %w", err)
	}
	j.ID = domain.ID(id)
	j.Status = domain.JobStatus(status)
	j.Payload, err = unmarshalMetadata(payloadJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal job payload: %w", err)
	}
	if t := parseTime(availableAt); t != nil {
		j.AvailableAt = *t
	}
	j.LockedAt = parseTime(lockedAt.String)
	if t := parseTime(createdAt); t != nil {
		j.CreatedAt = *t
	}
	if t := parseTime(updatedAt); t != nil {
		j.UpdatedAt = *t
	}
	return &j, nil
}
