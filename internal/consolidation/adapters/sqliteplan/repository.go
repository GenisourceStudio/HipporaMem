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
	return &Repository{db:db}, nil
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
	_, err = r.db.ExecContext(ctx, `INSERT INTO consolidation_plans(plan_id,status,record_json,created_at,updated_at)
		VALUES(?,?,?,?,?) ON CONFLICT(plan_id) DO NOTHING`,
		record.Plan.ID, string(record.Status), string(encoded), record.CreatedAt.UTC().Format(time.RFC3339Nano), record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil { return fmt.Errorf("persist prepared consolidation plan: %w", err) }
	existing, err := r.Get(ctx, record.Plan.ID)
	if err != nil { return err }
	existingJSON, _ := json.Marshal(existing)
	if string(existingJSON) != string(encoded) { return ports.ErrPlanStateConflict }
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
	if err := tx.Commit(); err != nil { return consolidation.PlanRecord{}, fmt.Errorf("commit plan lifecycle transition: %w", err) }
	return record, nil
}

var _ ports.PlanRepository = (*Repository)(nil)
