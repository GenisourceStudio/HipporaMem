package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hippora/internal/domain"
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

// Claim atomically dequeues the next available job. A job is available when it
// is (a) pending and available_at <= now, or (b) processing but its lease has
// expired (worker crashed). The winner sets status=processing and locked_at =
// lease-until, keyed to workerID.
func (r *jobRepo) Claim(ctx context.Context, workerID string, until time.Time) (*domain.Job, error) {
	now := time.Now().UTC().Format(timeRFC3339Nano)
	leaseUntil := until.UTC().Format(timeRFC3339Nano)

	// Claim the best candidate in a single atomic UPDATE ... RETURNING.
	row := r.db.QueryRowContext(ctx, `
		UPDATE jobs
		SET status = 'processing',
			worker_id = ?,
			locked_at = ?,
			attempt_count = attempt_count + 1,
			updated_at = ?
		WHERE id = (
			SELECT id FROM jobs
			WHERE (status = 'pending' AND available_at <= ?)
			   OR (status = 'processing' AND locked_at < ?)
			ORDER BY available_at ASC
			LIMIT 1
		)
		RETURNING id, job_type, idempotency_key, status, payload_json,
			attempt_count, max_attempts, available_at, locked_at,
			last_error, worker_id, created_at, updated_at`,
		workerID, leaseUntil, now, now, now,
	)
	return scanJob(row)
}

func (r *jobRepo) Complete(ctx context.Context, id domain.ID) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE jobs SET status='succeeded', locked_at=NULL, updated_at=? WHERE id=?`,
		nowISO(), id.String())
	if err != nil {
		return fmt.Errorf("complete job: %w", err)
	}
	return nil
}

func (r *jobRepo) Fail(ctx context.Context, id domain.ID, errMsg string, retryAt time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE jobs SET status='retrying', last_error=?, available_at=?, locked_at=NULL, updated_at=? WHERE id=?`,
		errMsg, retryAt.UTC().Format(timeRFC3339Nano), nowISO(), id.String())
	if err != nil {
		return fmt.Errorf("fail job: %w", err)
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
