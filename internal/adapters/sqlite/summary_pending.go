package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
	"fmt"

	"hippora/internal/storage"
)

type summaryPendingRepo struct{ db sqlExecutor }

func (s *Store) SummaryPending() storage.SummaryPendingRepository {
	return &summaryPendingRepo{db: s.db}
}

func (r *summaryPendingRepo) Append(ctx context.Context, agentID, projectID string, turn storage.SummaryTurn, tokenDelta int, at time.Time) error {
	turnJSON, err := json.Marshal(turn)
	if err != nil {
		return fmt.Errorf("marshal summary turn: %w", err)
	}
	atText := at.UTC().Format(timeRFC3339Nano)
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO summary_pending (
			agent_id, project_id, turns_json, tokens, last_message_at
		) VALUES (?, ?, json_array(json(?)), ?, ?)
		ON CONFLICT(agent_id, project_id) DO UPDATE SET
			turns_json = json_insert(summary_pending.turns_json, '$[#]', json(?)),
			tokens = summary_pending.tokens + excluded.tokens,
			last_message_at = excluded.last_message_at
	`, agentID, projectID, string(turnJSON), tokenDelta, atText, string(turnJSON))
	if err != nil {
		return fmt.Errorf("append pending summary turn: %w", err)
	}
	return nil
}

// TakeReady removes all threshold-crossed batches and returns their snapshots.
// The caller must create summary jobs in the same transaction so an enqueue
// failure rolls the deletion back and preserves the pending turns.
func (r *summaryPendingRepo) TakeReady(ctx context.Context, now time.Time, tokenThreshold int, idleAfter time.Duration) ([]*storage.PendingSummary, error) {
	idleCutoff := now.Add(-idleAfter).UTC().Format(timeRFC3339Nano)
	rows, err := r.db.QueryContext(ctx, `
		DELETE FROM summary_pending
		WHERE turns_json <> '[]'
		  AND (tokens >= ? OR julianday(last_message_at) <= julianday(?))
		RETURNING agent_id, project_id, turns_json, tokens, last_message_at
	`, tokenThreshold, idleCutoff)
	if err != nil {
		return nil, fmt.Errorf("take ready summary batches: %w", err)
	}
	defer rows.Close()

	var out []*storage.PendingSummary
	for rows.Next() {
		var p storage.PendingSummary
		var turnsJSON, last string
		if err := rows.Scan(&p.AgentID, &p.ProjectID, &turnsJSON, &p.Tokens, &last); err != nil {
			return nil, fmt.Errorf("scan taken summary batch: %w", err)
		}
		if err := json.Unmarshal([]byte(turnsJSON), &p.Turns); err != nil {
			return nil, fmt.Errorf("decode taken summary batch: %w", err)
		}
		if parsed := parseTime(last); parsed != nil {
			p.LastMessageAt = *parsed
		}
		out = append(out, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read taken summary batches: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close taken summary batches: %w", err)
	}
	return out, nil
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
