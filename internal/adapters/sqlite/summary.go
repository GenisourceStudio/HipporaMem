package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// summaryRepo implements storage.SummaryRepository over the schema-v4 tables.
type summaryRepo struct{ db *sql.DB }

func (s *Store) Summaries() storage.SummaryRepository { return &summaryRepo{db: s.db} }

// Create inserts a summary and indexes it in the FTS table atomically.
func (r *summaryRepo) Create(ctx context.Context, sum *domain.Summary) error {
	dia, err := json.Marshal(sum.DiaIDs)
	if err != nil {
		return fmt.Errorf("marshal dia_ids: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	created, updated := nowISO(), nowISO()
	if !sum.CreatedAt.IsZero() {
		created = sum.CreatedAt.UTC().Format(timeRFC3339Nano)
	}
	if !sum.UpdatedAt.IsZero() {
		updated = sum.UpdatedAt.UTC().Format(timeRFC3339Nano)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO summaries (id, owner_id, agent_id, project_id, content, dia_ids_json, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		sum.ID.String(), sum.OwnerID, sum.AgentID, sum.ProjectID, sum.Content, dia, created, updated); err != nil {
		return fmt.Errorf("insert summary: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO summaries_fts (summary_id, content) VALUES (?, ?)`, sum.ID.String(), sum.Content); err != nil {
		return fmt.Errorf("index summary fts: %w", err)
	}
	return tx.Commit()
}

// Search returns summaries matching query via FTS5 trigram, scoped to
// agent/project. FTS rank decides relevance order.
func (r *summaryRepo) Search(ctx context.Context, query, agentID, projectID string, limit int) ([]*domain.Summary, error) {
	fts := toFTSQuery(query)
	if fts == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.owner_id, s.agent_id, s.project_id, s.content, s.dia_ids_json, s.created_at, s.updated_at
		FROM summaries_fts f
		JOIN summaries s ON s.id = f.summary_id
		WHERE summaries_fts MATCH ? AND s.agent_id = ? AND s.project_id = ?
		ORDER BY rank
		LIMIT ?`, fts, agentID, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("summary fts search: %w", err)
	}
	defer rows.Close()

	var out []*domain.Summary
	for rows.Next() {
		var s domain.Summary
		var id, diaJSON, created, updated string
		if err := rows.Scan(&id, &s.OwnerID, &s.AgentID, &s.ProjectID, &s.Content, &diaJSON, &created, &updated); err != nil {
			return nil, err
		}
		s.ID = domain.ID(id)
		if err := json.Unmarshal([]byte(diaJSON), &s.DiaIDs); err != nil {
			return nil, err
		}
		if t := parseTime(created); t != nil {
			s.CreatedAt = *t
		}
		if t := parseTime(updated); t != nil {
			s.UpdatedAt = *t
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

// List returns all summaries, optionally scoped by agent/project.
func (r *summaryRepo) List(ctx context.Context, agentID, projectID string) ([]*domain.Summary, error) {
	query := `SELECT id, owner_id, agent_id, project_id, content, dia_ids_json, created_at, updated_at FROM summaries`
	var args []any
	if agentID != "" || projectID != "" {
		query += ` WHERE agent_id = ? AND project_id = ?`
		args = append(args, agentID, projectID)
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil { return nil, err }
	defer rows.Close()

	var out []*domain.Summary
	for rows.Next() {
		var s domain.Summary
		var id, diaJSON, created, updated string
		if err := rows.Scan(&id, &s.OwnerID, &s.AgentID, &s.ProjectID, &s.Content, &diaJSON, &created, &updated); err != nil {
			return nil, err
		}
		s.ID = domain.ID(id)
		if err := json.Unmarshal([]byte(diaJSON), &s.DiaIDs); err != nil { return nil, err }
		if t := parseTime(created); t != nil { s.CreatedAt = *t }
		if t := parseTime(updated); t != nil { s.UpdatedAt = *t }
		out = append(out, &s)
	}
	return out, rows.Err()
}
