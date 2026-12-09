package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"hippora/internal/domain"
)

type memoryRepo struct{ db sqlExecutor }

func (r *memoryRepo) Create(ctx context.Context, m *domain.Memory) error {
	meta, err := marshalMetadata(m.Metadata)
	if err != nil {
		return fmt.Errorf("marshal memory metadata: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO memories (
			id, scope_type, agent_id, project_id,
			cognitive_type, content_category, content, normalized_content,
			confidence, importance, status, valid_from, valid_until,
			created_at, updated_at, last_accessed_at, access_count,
			current_version, metadata_json
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID.String(), string(memoryScopeType(m.ScopeType, m.ProjectID)), m.AgentID, m.ProjectID,
		string(m.CognitiveType), string(m.ContentCategory), m.Content, m.NormalizedContent,
		m.Confidence, m.Importance, string(m.Status), fmtTime(m.ValidFrom), fmtTime(m.ValidUntil),
		nowISO(), nowISO(), fmtTime(m.LastAccessedAt), m.AccessCount,
		m.CurrentVersion, meta,
	)
	if err != nil {
		return fmt.Errorf("insert memory: %w", err)
	}

	// Keep the FTS index in sync (derived data; rebuildable from canonical).
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO memories_fts (memory_id, content) VALUES (?, ?)`,
		m.ID.String(), m.Content); err != nil {
		return fmt.Errorf("index memory: %w", err)
	}
	return nil
}

func (r *memoryRepo) Get(ctx context.Context, id domain.ID) (*domain.Memory, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, scope_type, agent_id, project_id,
			cognitive_type, content_category, content, normalized_content,
			confidence, importance, status, valid_from, valid_until,
			created_at, updated_at, last_accessed_at, access_count,
			current_version, metadata_json
		FROM memories WHERE id = ?`, id.String())
	return scanMemory(row)
}

func (r *memoryRepo) Update(ctx context.Context, m *domain.Memory) error {
	// Keep canonical memory data and its derived FTS row atomic for callers
	// using the repository directly. Transaction-bound repositories reuse the
	// caller's transaction.
	if db, ok := r.db.(*sql.DB); ok {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin memory update transaction: %w", err)
		}
		if err := (&memoryRepo{db: tx}).update(ctx, m); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit memory update transaction: %w", err)
		}
		return nil
	}
	return r.update(ctx, m)
}

func (r *memoryRepo) update(ctx context.Context, m *domain.Memory) error {
	meta, err := marshalMetadata(m.Metadata)
	if err != nil {
		return fmt.Errorf("marshal memory metadata: %w", err)
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE memories SET
			scope_type=?, agent_id=?, project_id=?,
			cognitive_type=?, content_category=?, content=?, normalized_content=?,
			confidence=?, importance=?, status=?, valid_from=?, valid_until=?,
			updated_at=?, last_accessed_at=?, access_count=?,
			current_version=?, metadata_json=?
		WHERE id = ?`,
		string(memoryScopeType(m.ScopeType, m.ProjectID)), m.AgentID, m.ProjectID,
		string(m.CognitiveType), string(m.ContentCategory), m.Content, m.NormalizedContent,
		m.Confidence, m.Importance, string(m.Status), fmtTime(m.ValidFrom), fmtTime(m.ValidUntil),
		nowISO(), fmtTime(m.LastAccessedAt), m.AccessCount,
		m.CurrentVersion, meta, m.ID.String(),
	)
	if err != nil {
		return fmt.Errorf("update memory: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound("memory")
	}

	// FTS5 is derived from canonical content. Replace the indexed row whenever
	// a memory changes so keyword search cannot return stale text or miss the
	// new content. This runs in the same transaction as the canonical update.
	if _, err := r.db.ExecContext(ctx, `DELETE FROM memories_fts WHERE memory_id = ?`, m.ID.String()); err != nil {
		return fmt.Errorf("deindex memory before update: %w", err)
	}
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO memories_fts (memory_id, content) VALUES (?, ?)`,
		m.ID.String(), m.Content); err != nil {
		return fmt.Errorf("reindex updated memory: %w", err)
	}
	return nil
}

func (r *memoryRepo) Delete(ctx context.Context, id domain.ID) error {
	// Logical delete: transition to StatusDeleted. Retrieval paths must exclude
	// deleted memories (docs 08 §12).
	res, err := r.db.ExecContext(ctx,
		`UPDATE memories SET status=?, updated_at=? WHERE id=?`,
		string(domain.StatusDeleted), nowISO(), id.String())
	if err != nil {
		return fmt.Errorf("delete memory: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound("memory")
	}

	// Remove from the FTS index immediately so deleted memories are never
	// returned by search (docs 08 §12).
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM memories_fts WHERE memory_id = ?`, id.String()); err != nil {
		return fmt.Errorf("deindex memory: %w", err)
	}
	return nil
}

// UpdateStatus transitions a memory's lifecycle status (docs 08 §4).
func (r *memoryRepo) UpdateStatus(ctx context.Context, id domain.ID, status domain.LifecycleStatus) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE memories SET status=?, updated_at=? WHERE id=?`,
		string(status), nowISO(), id.String())
	if err != nil {
		return fmt.Errorf("update memory status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound("memory")
	}
	return nil
}

// ListActive returns active memories in scope (for candidate recall in dedup).
func (r *memoryRepo) ListActive(ctx context.Context, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error) {
	if limit <= 0 {
		limit = 20
	}
	where, args := buildFilter(filter)
	args = append(args, limit)

	query := `
		SELECT m.id, m.scope_type, m.agent_id, m.project_id,
			m.cognitive_type, m.content_category, m.content, m.normalized_content,
			m.confidence, m.importance, m.status, m.valid_from, m.valid_until,
			m.created_at, m.updated_at, m.last_accessed_at, m.access_count,
			m.current_version, m.metadata_json,
			1.0 AS score
		FROM memories m
		WHERE m.status = ?` + where + `
		ORDER BY m.updated_at DESC
		LIMIT ?`

	args = append([]any{string(domain.StatusActive)}, args...)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list active: %w", err)
	}
	defer rows.Close()
	return collectResults(rows, "recall")
}

// List returns memories by status (all non-deleted when statuses is empty).
func (r *memoryRepo) List(ctx context.Context, filter domain.SearchFilter, statuses []domain.LifecycleStatus, limit int) ([]domain.SearchResult, error) {
	if limit <= 0 {
		limit = 100
	}

	// Build a status clause: explicit statuses, or "not deleted" default.
	var statusClause string
	var statusArgs []any
	if len(statuses) > 0 {
		phs := make([]string, len(statuses))
		for i, st := range statuses {
			phs[i] = "?"
			statusArgs = append(statusArgs, string(st))
		}
		statusClause = "m.status IN (" + strings.Join(phs, ",") + ")"
	} else {
		statusClause = "m.status != ?"
		statusArgs = append(statusArgs, string(domain.StatusDeleted))
	}

	// Scope-only filter (no lifecycle exclusion, so explicit statuses like
	// "deleted" still work for the inspector).
	scope := ""
	var scopeArgs []any
	if filter.AgentID != "" || filter.ProjectID != "" || len(filter.ScopeTypes) > 0 {
		visibility, args := buildVisibilityFilter(filter)
		scope = " AND " + visibility
		scopeArgs = args
	}

	query := `
		SELECT m.id, m.scope_type, m.agent_id, m.project_id,
			m.cognitive_type, m.content_category, m.content, m.normalized_content,
			m.confidence, m.importance, m.status, m.valid_from, m.valid_until,
			m.created_at, m.updated_at, m.last_accessed_at, m.access_count,
			m.current_version, m.metadata_json,
			1.0 AS score
		FROM memories m
		WHERE ` + statusClause + scope + `
		ORDER BY m.updated_at DESC
		LIMIT ?`

	args := append(statusArgs, scopeArgs...)
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list memories: %w", err)
	}
	defer rows.Close()
	return collectResults(rows, "list")
}

// scanMemory scans a single memory row.
func scanMemory(row *sql.Row) (*domain.Memory, error) {
	var m domain.Memory
	var id, scopeType, agentID, projectID string
	var ct, cc, status string
	var validFrom, validUntil, lastAccessed sql.NullString
	var createdAt, updatedAt string
	var metaJSON []byte

	err := row.Scan(
		&id, &scopeType, &agentID, &projectID,
		&ct, &cc, &m.Content, &m.NormalizedContent,
		&m.Confidence, &m.Importance, &status, &validFrom, &validUntil,
		&createdAt, &updatedAt, &lastAccessed, &m.AccessCount,
		&m.CurrentVersion, &metaJSON,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("memory")
		}
		return nil, fmt.Errorf("scan memory: %w", err)
	}

	m.ID = domain.ID(id)
	m.ScopeType = domain.ScopeType(scopeType)
	m.AgentID = agentID
	m.ProjectID = projectID
	m.CognitiveType = domain.CognitiveType(ct)
	m.ContentCategory = domain.ContentCategory(cc)
	m.Status = domain.LifecycleStatus(status)
	m.ValidFrom = parseTime(validFrom.String)
	m.ValidUntil = parseTime(validUntil.String)
	m.LastAccessedAt = parseTime(lastAccessed.String)
	if t := parseTime(createdAt); t != nil {
		m.CreatedAt = *t
	}
	if t := parseTime(updatedAt); t != nil {
		m.UpdatedAt = *t
	}
	m.Metadata, err = unmarshalMetadata(metaJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal memory metadata: %w", err)
	}
	return &m, nil
}

 
// memoryScopeType normalizes legacy zero values to the single-user default.
func memoryScopeType(scopeType domain.ScopeType, projectID string) domain.ScopeType {
	if scopeType.Valid() {
		return scopeType
	}
	if projectID != "" {
		return domain.ScopeProject
	}
	return domain.ScopePersonal
}
