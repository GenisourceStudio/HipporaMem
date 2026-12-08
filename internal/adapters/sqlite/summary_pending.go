package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"hippora/internal/storage"
)

type summaryPendingRepo struct{ db *sql.DB }

func (s *Store) SummaryPending() storage.SummaryPendingRepository {
	return &summaryPendingRepo{db: s.db}
}

func (r *summaryPendingRepo) Upsert(ctx context.Context, p *storage.PendingSummary) error {
	turns, err := json.Marshal(p.Turns)
	if err != nil {
		return fmt.Errorf("marshal pending turns: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO summary_pending (agent_id, project_id, turns_json, tokens, last_message_at)
		VALUES (?,?,?,?,?)
		ON CONFLICT(agent_id, project_id) DO UPDATE SET
			turns_json = excluded.turns_json,
			tokens = excluded.tokens,
			last_message_at = excluded.last_message_at`,
		p.AgentID, p.ProjectID, turns, p.Tokens, p.LastMessageAt.UTC().Format(timeRFC3339Nano))
	return err
}

func (r *summaryPendingRepo) List(ctx context.Context) ([]*storage.PendingSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT agent_id, project_id, turns_json, tokens, last_message_at
		FROM summary_pending`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*storage.PendingSummary
	for rows.Next() {
		var p storage.PendingSummary
		var turnsJSON, last string
		if err := rows.Scan(&p.AgentID, &p.ProjectID, &turnsJSON, &p.Tokens, &last); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(turnsJSON), &p.Turns); err != nil {
			return nil, err
		}
		t := parseTime(last)
		if t != nil {
			p.LastMessageAt = *t
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (r *summaryPendingRepo) Delete(ctx context.Context, agentID, projectID string) error {
	_, err := r.db.ExecContext(ctx,
		`DELETE FROM summary_pending WHERE agent_id = ? AND project_id = ?`, agentID, projectID)
	return err
}
