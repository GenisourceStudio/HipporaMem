package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"hippora/internal/domain"
)

type eventRepo struct{ db sqlExecutor }

func (r *eventRepo) Create(ctx context.Context, e *domain.Event) error {
	// Keep the event and its idempotency registration atomic even when this
	// repository is used outside a larger application transaction.
	if db, ok := r.db.(*sql.DB); ok {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil { return fmt.Errorf("begin event create transaction: %w", err) }
		if err := (&eventRepo{db: tx}).create(ctx, e); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil { return fmt.Errorf("commit event create transaction: %w", err) }
		return nil
	}
	return r.create(ctx, e)
}

func (r *eventRepo) create(ctx context.Context, e *domain.Event) error {
	meta, err := marshalMetadata(e.Metadata)
	if err != nil { return fmt.Errorf("marshal event metadata: %w", err) }
	scopeType := memoryScopeType(e.ScopeType, e.ProjectID)
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO events (
			id, scope_type, agent_id, project_id, event_type,
			source_ref, idempotency_key, payload_hash, occurred_at, received_at,
			processing_status, metadata_json
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID.String(), string(scopeType), e.AgentID, e.ProjectID, e.EventType,
		e.SourceRef, e.IdempotencyKey, e.PayloadHash, e.OccurredAt.UTC().Format(timeRFC3339Nano),
		e.ReceivedAt.UTC().Format(timeRFC3339Nano), string(e.ProcessingStatus), meta)
	if err != nil { return fmt.Errorf("insert event: %w", err) }
	if e.IdempotencyKey != "" {
		_, err = r.db.ExecContext(ctx, `
			INSERT INTO event_idempotency_keys (
				scope_type, agent_id, project_id, event_type, idempotency_key, event_id
			) VALUES (?,?,?,?,?,?)`,
			string(scopeType), e.AgentID, e.ProjectID, e.EventType, e.IdempotencyKey, e.ID.String())
		if err != nil { return fmt.Errorf("register event idempotency key: %w", err) }
	}
	return nil
}

func (r *eventRepo) Get(ctx context.Context, id domain.ID) (*domain.Event, error) {
	row := r.db.QueryRowContext(ctx, selectEvent+` WHERE id = ?`, id.String())
	return scanEvent(row)
}

func (r *eventRepo) GetByIdempotencyKey(ctx context.Context, key string, scope domain.EventScope) (*domain.Event, error) {
	row := r.db.QueryRowContext(ctx, selectEvent+`
		WHERE id = (
			SELECT event_id FROM event_idempotency_keys
			WHERE scope_type = ? AND agent_id = ? AND project_id = ?
			  AND event_type = ? AND idempotency_key = ?
		)`, string(scope.ScopeType), scope.AgentID, scope.ProjectID, scope.EventType, key)
	return scanEvent(row)
}

func (r *eventRepo) UpdateStatus(ctx context.Context, id domain.ID, status domain.ProcessingStatus) error {
	res, err := r.db.ExecContext(ctx, `UPDATE events SET processing_status = ? WHERE id = ?`, string(status), id.String())
	if err != nil { return fmt.Errorf("update event status: %w", err) }
	n, err := res.RowsAffected()
	if err != nil { return err }
	if n == 0 { return notFound("event") }
	return nil
}

const selectEvent = `
	SELECT id, scope_type, agent_id, project_id, event_type,
		source_ref, idempotency_key, payload_hash, occurred_at, received_at,
		processing_status, metadata_json
	FROM events`

func scanEvent(row *sql.Row) (*domain.Event, error) {
	var e domain.Event
	var id, occurredAt, receivedAt string
	var metaJSON []byte
	err := row.Scan(&id, &e.ScopeType, &e.AgentID, &e.ProjectID, &e.EventType,
		&e.SourceRef, &e.IdempotencyKey, &e.PayloadHash, &occurredAt, &receivedAt,
		&e.ProcessingStatus, &metaJSON)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) { return nil, notFound("event") }
		return nil, fmt.Errorf("scan event: %w", err)
	}
	e.ID = domain.ID(id)
	if t := parseTime(occurredAt); t != nil { e.OccurredAt = *t }
	if t := parseTime(receivedAt); t != nil { e.ReceivedAt = *t }
	e.Metadata, err = unmarshalMetadata(metaJSON)
	if err != nil { return nil, fmt.Errorf("unmarshal event metadata: %w", err) }
	return &e, nil
}
