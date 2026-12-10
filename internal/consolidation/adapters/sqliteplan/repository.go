// Package sqliteplan implements the Consolidation Plan Repository on SQLite.
// It owns only plan lifecycle records; canonical memories and execution
// idempotency remain owned by Core Storage.
package sqliteplan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	consolidation "hippora/internal/consolidation/domain"
	"hippora/internal/consolidation/ports"
)

type Repository struct { db *sql.DB }

func Open(ctx context.Context, path string) (*Repository, error) {
	if strings.TrimSpace(path) == "" { return nil, errors.New("SQLite plan repository path is required") }
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil { return nil, fmt.Errorf("create plan database directory: %w", err) }
		}
	}
	dsn := path
	if path == ":memory:" { dsn = "file:hippora-plan-memory?mode=memory&cache=shared" }
	sep := "?"
	if strings.Contains(dsn, "?") { sep = "&" }
	dsn += sep + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil { return nil, fmt.Errorf("open SQLite plan repository: %w", err) }
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); return nil, fmt.Errorf("ping SQLite plan repository: %w", err) }
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil { _ = db.Close(); return nil, fmt.Errorf("enable plan repository WAL: %w", err) }
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.Chmod(path, 0o600); err != nil { _ = db.Close(); return nil, fmt.Errorf("restrict plan database permissions: %w", err) }
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS consolidation_plans (
		plan_id TEXT PRIMARY KEY,
		status TEXT NOT NULL CHECK(status IN ('prepared','applied','rejected','stale')),
		record_json TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil { _ = db.Close(); return nil, fmt.Errorf("create consolidation_plans: %w", err) }
	if _, err := db.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS idx_consolidation_plans_status_updated ON consolidation_plans(status, updated_at)"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("index consolidation plan lifecycle: %w", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS consolidation_plan_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		plan_id TEXT NOT NULL,
		event_type TEXT NOT NULL,
		actor TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '',
		occurred_at TEXT NOT NULL,
		FOREIGN KEY(plan_id) REFERENCES consolidation_plans(plan_id)
	)`); err != nil { _ = db.Close(); return nil, fmt.Errorf("create consolidation_plan_events: %w", err) }
	if _, err := db.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS idx_consolidation_plan_events_plan_id ON consolidation_plan_events(plan_id, id)"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("index consolidation plan events: %w", err)
	}
	return &Repository{db:db}, nil
}


// List returns plans ordered by most recently updated. BeforeID is an optional
// stable descending plan_id cursor; a nil Status includes every lifecycle state.
func (r *Repository) List(ctx context.Context, filter consolidation.PlanListFilter) ([]consolidation.PlanRecord, error) {
	if r == nil || r.db == nil { return nil, errors.New("SQLite plan repository is not configured") }
	limit := filter.Limit
	if limit <= 0 || limit > 200 { limit = 50 }
	query := "SELECT record_json FROM consolidation_plans"
	args := []any{}
	clauses := []string{}
	if filter.Status != nil { clauses = append(clauses, "status=?"); args = append(args, string(*filter.Status)) }
	if filter.BeforeID > 0 { clauses = append(clauses, "rowid<?"); args = append(args, filter.BeforeID) }
	if len(clauses) > 0 { query += " WHERE " + strings.Join(clauses, " AND ") }
	query += " ORDER BY updated_at DESC, rowid DESC LIMIT ?"
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil { return nil, fmt.Errorf("list consolidation plans: %w", err) }
	defer rows.Close()
	result := make([]consolidation.PlanRecord, 0)
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil { return nil, fmt.Errorf("scan consolidation plan: %w", err) }
		var record consolidation.PlanRecord
		if err := json.Unmarshal([]byte(encoded), &record); err != nil { return nil, fmt.Errorf("decode listed consolidation plan: %w", err) }
		if err := record.Validate(); err != nil { return nil, fmt.Errorf("validate listed consolidation plan: %w", err) }
		result = append(result, record)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate consolidation plans: %w", err) }
	return result, nil
}

// ListRecoverablePlans discovers Prepared and Applied plans for explicit
// operator-driven execution/replay. It never performs recovery implicitly.
func (r *Repository) ListRecoverablePlans(ctx context.Context, limit int) ([]consolidation.PlanRecord, error) {
	if r == nil || r.db == nil { return nil, errors.New("SQLite plan repository is not configured") }
	if limit <= 0 || limit > 200 { limit = 50 }
	rows, err := r.db.QueryContext(ctx, `SELECT record_json FROM consolidation_plans
		WHERE status IN (?,?) ORDER BY updated_at ASC, rowid ASC LIMIT ?`,
		string(consolidation.PlanPrepared), string(consolidation.PlanApplied), limit)
	if err != nil { return nil, fmt.Errorf("list recoverable consolidation plans: %w", err) }
	defer rows.Close()
	result := make([]consolidation.PlanRecord, 0)
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil { return nil, err }
		var record consolidation.PlanRecord
		if err := json.Unmarshal([]byte(encoded), &record); err != nil { return nil, fmt.Errorf("decode recoverable plan: %w", err) }
		if err := record.Validate(); err != nil { return nil, fmt.Errorf("validate recoverable plan: %w", err) }
		result = append(result, record)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result, nil
}

func (r *Repository) Events(ctx context.Context, planID string, limit int) ([]consolidation.PlanEvent, error) {
	if r == nil || r.db == nil { return nil, errors.New("SQLite plan repository is not configured") }
	if limit <= 0 || limit > 500 { limit = 100 }
	rows, err := r.db.QueryContext(ctx, `SELECT id,plan_id,event_type,actor,reason,occurred_at
		FROM consolidation_plan_events WHERE plan_id=? ORDER BY id DESC LIMIT ?`, planID, limit)
	if err != nil { return nil, fmt.Errorf("load consolidation plan events: %w", err) }
	defer rows.Close()
	result := make([]consolidation.PlanEvent, 0)
	for rows.Next() {
		var event consolidation.PlanEvent
		var occurred string
		if err := rows.Scan(&event.ID,&event.PlanID,&event.Type,&event.Actor,&event.Reason,&occurred); err != nil { return nil, err }
		event.OccurredAt, err = time.Parse(time.RFC3339Nano, occurred)
		if err != nil { return nil, fmt.Errorf("parse plan event timestamp: %w", err) }
		result = append(result,event)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result,nil
}

func (r *Repository) AppendEvent(ctx context.Context, event consolidation.PlanEvent) error {
	if r == nil || r.db == nil { return errors.New("SQLite plan repository is not configured") }
	if strings.TrimSpace(event.PlanID)=="" || strings.TrimSpace(string(event.Type))=="" || event.OccurredAt.IsZero() {
		return errors.New("plan event requires plan ID, type, and timestamp")
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO consolidation_plan_events(plan_id,event_type,actor,reason,occurred_at)
		VALUES(?,?,?,?,?)`,event.PlanID,string(event.Type),event.Actor,event.Reason,event.OccurredAt.UTC().Format(time.RFC3339Nano))
	if err != nil { return fmt.Errorf("append consolidation plan event: %w",err) }
	return nil
}

func appendEventTx(ctx context.Context, tx *sql.Tx, event consolidation.PlanEvent) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO consolidation_plan_events(plan_id,event_type,actor,reason,occurred_at)
		VALUES(?,?,?,?,?)`, event.PlanID, string(event.Type), event.Actor, event.Reason, event.OccurredAt.UTC().Format(time.RFC3339Nano))
	return err
}

func (r *Repository) Close() error {
	if r == nil || r.db == nil { return nil }
	return r.db.Close()
}

func (r *Repository) SavePrepared(ctx context.Context, record consolidation.PlanRecord) error {
	if r == nil || r.db == nil { return errors.New("SQLite plan repository is not configured") }
	if record.Status != consolidation.PlanPrepared { return errors.New("only prepared plans can be initially persisted") }
	if err := record.Validate(); err != nil { return fmt.Errorf("validate prepared plan record: %w", err) }
	encoded, err := json.Marshal(record)
	if err != nil { return fmt.Errorf("encode prepared plan record: %w", err) }
	tx, err := r.db.BeginTx(ctx,nil)
	if err != nil { return fmt.Errorf("begin prepared plan save: %w",err) }
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO consolidation_plans(plan_id,status,record_json,created_at,updated_at)
		VALUES(?,?,?,?,?) ON CONFLICT(plan_id) DO NOTHING`,
		record.Plan.ID,string(record.Status),string(encoded),record.CreatedAt.UTC().Format(time.RFC3339Nano),record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil { return fmt.Errorf("persist prepared consolidation plan: %w",err) }
	inserted, err := result.RowsAffected()
	if err != nil { return fmt.Errorf("check prepared plan insert: %w",err) }
	if inserted == 1 {
		if err := appendEventTx(ctx,tx,consolidation.PlanEvent{PlanID:record.Plan.ID,Type:consolidation.PlanEventPrepared,OccurredAt:record.CreatedAt}); err != nil {
			return fmt.Errorf("audit prepared plan: %w",err)
		}
	} else {
		var existing string
		if err := tx.QueryRowContext(ctx,"SELECT record_json FROM consolidation_plans WHERE plan_id=?",record.Plan.ID).Scan(&existing); err != nil {
			return fmt.Errorf("read existing plan after idempotent insert: %w",err)
		}
		var decoded consolidation.PlanRecord
		if err := json.Unmarshal([]byte(existing),&decoded); err != nil { return fmt.Errorf("decode existing plan: %w",err) }
		existingFingerprint, existingErr := decoded.Plan.Fingerprint()
		incomingFingerprint, incomingErr := record.Plan.Fingerprint()
		if existingErr != nil || incomingErr != nil || existingFingerprint != incomingFingerprint {
			return ports.ErrPlanStateConflict
		}
	}
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit prepared plan: %w",err) }
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (consolidation.PlanRecord, error) {
	if r == nil || r.db == nil { return consolidation.PlanRecord{}, errors.New("SQLite plan repository is not configured") }
	var encoded string
	err := r.db.QueryRowContext(ctx, "SELECT record_json FROM consolidation_plans WHERE plan_id=?", id).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) { return consolidation.PlanRecord{}, ports.ErrPlanNotFound }
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("load consolidation plan: %w", err) }
	var record consolidation.PlanRecord
	if err := json.Unmarshal([]byte(encoded), &record); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("decode consolidation plan record: %w", err) }
	if err := record.Validate(); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("stored consolidation plan is invalid: %w", err) }
	return record, nil
}

// Approve records a human approval without changing the lifecycle state.
// It is a one-way compare-and-swap while the Plan is still Prepared.
func (r *Repository) Approve(ctx context.Context, id, actor string, now time.Time) (consolidation.PlanRecord, error) {
	if r == nil || r.db == nil { return consolidation.PlanRecord{}, errors.New("SQLite plan repository is not configured") }
	actor = strings.TrimSpace(actor)
	if actor == "" { return consolidation.PlanRecord{}, errors.New("plan approver is required") }
	if now.IsZero() { return consolidation.PlanRecord{}, errors.New("plan approval timestamp is required") }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("begin plan approval: %w", err) }
	defer tx.Rollback()
	var encoded string
	err = tx.QueryRowContext(ctx, "SELECT record_json FROM consolidation_plans WHERE plan_id=?", id).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) { return consolidation.PlanRecord{}, ports.ErrPlanNotFound }
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("read plan before approval: %w", err) }
	var record consolidation.PlanRecord
	if err := json.Unmarshal([]byte(encoded), &record); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("decode plan before approval: %w", err) }
	if record.Status != consolidation.PlanPrepared || record.ApprovedAt != nil { return consolidation.PlanRecord{}, ports.ErrPlanStateConflict }
	approvedAt := now.UTC()
	record.ApprovedAt = &approvedAt
	record.ApprovedBy = actor
	record.UpdatedAt = approvedAt
	if err := record.Validate(); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("validate approved plan: %w", err) }
	updated, err := json.Marshal(record)
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("encode approved plan: %w", err) }
	result, err := tx.ExecContext(ctx, `UPDATE consolidation_plans SET record_json=?,updated_at=?
		WHERE plan_id=? AND status=?`, string(updated), approvedAt.Format(time.RFC3339Nano), id, string(consolidation.PlanPrepared))
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("persist plan approval: %w", err) }
	rows, err := result.RowsAffected()
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("check plan approval: %w", err) }
	if rows != 1 { return consolidation.PlanRecord{}, ports.ErrPlanStateConflict }
	if err := appendEventTx(ctx, tx, consolidation.PlanEvent{PlanID:id,Type:consolidation.PlanEventApproved,Actor:actor,OccurredAt:approvedAt}); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("audit plan approval: %w", err) }
	if err := tx.Commit(); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("commit plan approval: %w", err) }
	return record, nil
}

func (r *Repository) Transition(ctx context.Context, id string, expected, next consolidation.PlanStatus, reason string, now time.Time) (consolidation.PlanRecord, error) {
	if r == nil || r.db == nil { return consolidation.PlanRecord{}, errors.New("SQLite plan repository is not configured") }
	if now.IsZero() { return consolidation.PlanRecord{}, errors.New("plan transition timestamp is required") }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("begin plan lifecycle transition: %w", err) }
	defer tx.Rollback()
	var encoded string
	err = tx.QueryRowContext(ctx, "SELECT record_json FROM consolidation_plans WHERE plan_id=?", id).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) { return consolidation.PlanRecord{}, ports.ErrPlanNotFound }
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("read plan before transition: %w", err) }
	var record consolidation.PlanRecord
	if err := json.Unmarshal([]byte(encoded), &record); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("decode plan before transition: %w", err) }
	if record.Status != expected { return consolidation.PlanRecord{}, ports.ErrPlanStateConflict }
	if !record.CanTransitionTo(next) { return consolidation.PlanRecord{}, fmt.Errorf("invalid plan lifecycle transition %s -> %s", expected, next) }
	record.Status = next
	record.UpdatedAt = now.UTC()
	record.RejectionReason = ""
	record.AppliedAt = nil
	switch next {
	case consolidation.PlanApplied:
		applied := now.UTC()
		record.AppliedAt = &applied
	case consolidation.PlanRejected:
		if strings.TrimSpace(reason) == "" { return consolidation.PlanRecord{}, errors.New("rejection reason is required") }
		record.ApprovedAt = nil
		record.ApprovedBy = ""
		record.RejectionReason = strings.TrimSpace(reason)
	case consolidation.PlanStale:
		if strings.TrimSpace(reason) != "" { record.RejectionReason = strings.TrimSpace(reason) }
	}
	if err := record.Validate(); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("validate transitioned plan: %w", err) }
	updated, err := json.Marshal(record)
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("encode transitioned plan: %w", err) }
	result, err := tx.ExecContext(ctx, `UPDATE consolidation_plans SET status=?,record_json=?,updated_at=?
		WHERE plan_id=? AND status=?`, string(next), string(updated), record.UpdatedAt.Format(time.RFC3339Nano), id, string(expected))
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("write plan lifecycle transition: %w", err) }
	rows, err := result.RowsAffected()
	if err != nil { return consolidation.PlanRecord{}, fmt.Errorf("check plan lifecycle transition: %w", err) }
	if rows != 1 { return consolidation.PlanRecord{}, ports.ErrPlanStateConflict }
	eventType := consolidation.PlanEventStale
	if next == consolidation.PlanApplied { eventType = consolidation.PlanEventApplied }
	if next == consolidation.PlanRejected { eventType = consolidation.PlanEventRejected }
	if err := appendEventTx(ctx, tx, consolidation.PlanEvent{PlanID:id,Type:eventType,Reason:reason,OccurredAt:record.UpdatedAt}); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("audit plan transition: %w", err) }
	if err := tx.Commit(); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("commit plan lifecycle transition: %w", err) }
	return record, nil
}

var _ ports.PlanRepository = (*Repository)(nil)
var _ ports.PlanRecovery = (*Repository)(nil)
