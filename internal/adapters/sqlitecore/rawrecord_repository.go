package sqlitecore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func formatRawTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseRawTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return nil
	}
	return &t
}

// UpsertRawRecord inserts a raw record or returns the existing one for the
// same (agent_id, session_id, record_id) key. The bool is true when the row
// was newly inserted (false = existing / idempotent replay).
func (s *Store) UpsertRawRecord(ctx context.Context, r domain.RawRecord) (domain.RawRecord, bool, error) {
	if err := r.Validate(); err != nil {
		return domain.RawRecord{}, false, fmt.Errorf("validate raw record: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO raw_records(
		id, agent_id, session_id, source_uri, record_id, ordinal, occurred_at,
		payload, payload_format, content_hash, source_fingerprint, ingested_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(agent_id, session_id, record_id) DO NOTHING`,
		r.ID, r.AgentID, r.SessionID, r.SourceURI, r.RecordID, r.Ordinal,
		formatRawTime(r.OccurredAt), r.Payload, r.PayloadFormat, r.ContentHash,
		r.SourceFingerprint, r.IngestedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return domain.RawRecord{}, false, fmt.Errorf("upsert raw record: %w", err)
	}
	affected, _ := res.RowsAffected()
	existing, err := s.GetRawRecordBySource(ctx, r.AgentID, r.SessionID, r.RecordID)
	if err != nil {
		return domain.RawRecord{}, false, err
	}
	return existing, affected > 0, nil
}

func scanRawRecord(scan func(...any) error) (domain.RawRecord, error) {
	var r domain.RawRecord
	var occurred sql.NullString
	var ingested string
	if err := scan(&r.ID, &r.AgentID, &r.SessionID, &r.SourceURI, &r.RecordID, &r.Ordinal,
		&occurred, &r.Payload, &r.PayloadFormat, &r.ContentHash, &r.SourceFingerprint, &ingested); err != nil {
		return domain.RawRecord{}, err
	}
	r.OccurredAt = parseRawTime(occurred)
	if t, err := time.Parse(time.RFC3339Nano, ingested); err == nil {
		r.IngestedAt = t
	}
	return r, nil
}

func (s *Store) GetRawRecord(ctx context.Context, id string) (domain.RawRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, agent_id, session_id, source_uri, record_id, ordinal,
		occurred_at, payload, payload_format, content_hash, source_fingerprint, ingested_at
		FROM raw_records WHERE id=?`, id)
	r, err := scanRawRecord(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RawRecord{}, ports.ErrNotFound
	}
	if err != nil {
		return domain.RawRecord{}, fmt.Errorf("get raw record: %w", err)
	}
	return r, nil
}

func (s *Store) GetRawRecordBySource(ctx context.Context, agentID, sessionID, recordID string) (domain.RawRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, agent_id, session_id, source_uri, record_id, ordinal,
		occurred_at, payload, payload_format, content_hash, source_fingerprint, ingested_at
		FROM raw_records WHERE agent_id=? AND session_id=? AND record_id=?`, agentID, sessionID, recordID)
	r, err := scanRawRecord(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RawRecord{}, ports.ErrNotFound
	}
	if err != nil {
		return domain.RawRecord{}, fmt.Errorf("get raw record by source: %w", err)
	}
	return r, nil
}

func (s *Store) ListRawRecordsBySession(ctx context.Context, agentID, sessionID string) ([]domain.RawRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, agent_id, session_id, source_uri, record_id, ordinal,
		occurred_at, payload, payload_format, content_hash, source_fingerprint, ingested_at
		FROM raw_records WHERE agent_id=? AND session_id=? ORDER BY ordinal, id`, agentID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list raw records: %w", err)
	}
	defer rows.Close()
	out := make([]domain.RawRecord, 0)
	for rows.Next() {
		r, err := scanRawRecord(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CountRawRecords(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM raw_records").Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

var _ ports.RawRecordRepository = (*Store)(nil)

// ListMemoriesBySourceRecordID returns active/archived Memories linked to the
// given raw record (used by the RelationBuilder derived_from rule).
func (s *Store) ListMemoriesBySourceRecordID(ctx context.Context, sourceRecordID string, limit int) ([]domain.Memory, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, memory_type, content, scope_type, scope_id,
		importance, confidence, status, tags_json, entities_json, metadata_json, source_ref, source_refs_json,
		access_count, last_accessed_at, valid_from, valid_until, source_record_id, created_at, updated_at, deleted_at
		FROM memories WHERE source_record_id=? AND status IN ('active','archived') ORDER BY created_at, id LIMIT ?`, sourceRecordID, limit)
	if err != nil {
		return nil, fmt.Errorf("list memories by source record: %w", err)
	}
	defer rows.Close()
	out := make([]domain.Memory, 0)
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

var _ interface {
	ListMemoriesBySourceRecordID(context.Context, string, int) ([]domain.Memory, error)
} = (*Store)(nil)

// ListMemoriesForWorker pages Memories for the Background Worker using a
// (updated_at, id) keyset so that Memories created later (whose random hex
// ids may sort before older ones) are still scanned. Deleted Memories are
// excluded.
func (s *Store) ListMemoriesForWorker(ctx context.Context, afterUpdatedAt string, afterID domain.MemoryID, limit int) ([]domain.Memory, error) {
	if limit <= 0 { limit = 100 }
	if limit > 1000 { limit = 1000 }
	rows, err := s.db.QueryContext(ctx, `SELECT id, memory_type, content, scope_type, scope_id,
		importance, confidence, status, tags_json, entities_json, metadata_json, source_ref, source_refs_json,
		access_count, last_accessed_at, valid_from, valid_until, source_record_id, created_at, updated_at, deleted_at
		FROM memories WHERE (updated_at > ? OR (updated_at = ? AND id > ?)) AND status <> 'deleted'
		ORDER BY updated_at, id LIMIT ?`, afterUpdatedAt, afterUpdatedAt, string(afterID), limit)
	if err != nil { return nil, fmt.Errorf("list memories for worker: %w", err) }
	defer rows.Close()
	out := make([]domain.Memory, 0)
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil { return nil, err }
		out = append(out, m)
	}
	return out, rows.Err()
}
