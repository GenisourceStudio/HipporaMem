// Package sqlitedreaming is a persistent review-queue adapter for the
// dreaming proposal surface (the in-memory dreaming.Store disappears with the
// process; the hippora-review CLI needs durable proposals).
package sqlitedreaming

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"hippora/internal/extensions/dreaming"
)

// same transition table as the in-memory dreaming.Store.
var allowedTransitions = map[dreaming.Status][]dreaming.Status{
	dreaming.StatusProposed:   {dreaming.StatusPaused, dreaming.StatusApproved, dreaming.StatusRejected},
	dreaming.StatusPaused:     {dreaming.StatusProposed, dreaming.StatusRejected},
	dreaming.StatusApproved:   {dreaming.StatusApplied, dreaming.StatusRolledBack},
	dreaming.StatusRejected:   {},
	dreaming.StatusApplied:    {dreaming.StatusRolledBack},
	dreaming.StatusRolledBack: {},
}

type Store struct{ db *sql.DB }

func Open(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) Propose(ctx context.Context, p dreaming.Proposal) error {
	p.Status = dreaming.StatusProposed
	now := time.Now().UTC()
	p.CreatedAt, p.UpdatedAt = now, now
	if err := p.Validate(); err != nil {
		return err
	}
	ids, _ := json.Marshal(p.TargetIDs)
	_, err := s.db.ExecContext(ctx, `INSERT INTO review_proposals(id, scope_id, kind, target_ids_json, rationale, status, created_at, updated_at, reviewer, note)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO NOTHING`,
		p.ID, p.ScopeID, p.Kind, string(ids), p.Rationale, string(p.Status), p.CreatedAt.Format(time.RFC3339Nano), p.UpdatedAt.Format(time.RFC3339Nano), p.Reviewer, p.Note)
	return err
}

func (s *Store) List(ctx context.Context, status dreaming.Status) ([]dreaming.Proposal, error) {
	q := `SELECT id, scope_id, kind, target_ids_json, rationale, status, created_at, updated_at, reviewer, note FROM review_proposals`
	args := []any{}
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, string(status))
	}
	q += ` ORDER BY created_at, id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dreaming.Proposal{}
	for rows.Next() {
		var p dreaming.Proposal
		var ids string
		var created, updated string
		if err := rows.Scan(&p.ID, &p.ScopeID, &p.Kind, &ids, &p.Rationale, (*string)(&p.Status), &created, &updated, &p.Reviewer, &p.Note); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(ids), &p.TargetIDs)
		p.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, id string) (dreaming.Proposal, bool, error) {
	rows, err := s.List(ctx, "")
	if err != nil {
		return dreaming.Proposal{}, false, err
	}
	for _, p := range rows {
		if p.ID == id {
			return p, true, nil
		}
	}
	return dreaming.Proposal{}, false, nil
}

func (s *Store) Transition(ctx context.Context, id string, to dreaming.Status, actor, note string) error {
	var from string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM review_proposals WHERE id=?`, id).Scan(&from); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("unknown proposal %q", id)
		}
		return err
	}
	allowed := false
	for _, c := range allowedTransitions[dreaming.Status(from)] {
		if c == to {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("illegal transition %s -> %s", from, to)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `UPDATE review_proposals SET status=?, updated_at=?, reviewer=?, note=? WHERE id=?`, string(to), now, actor, note, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO review_proposal_events(proposal_id, at, from_status, to_status, actor, note) VALUES(?,?,?,?,?,?)`, id, now, from, string(to), actor, note)
	return err
}

func (s *Store) Events(ctx context.Context, id string) ([]dreaming.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, from_status, to_status, actor, note FROM review_proposal_events WHERE proposal_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dreaming.Event{}
	for rows.Next() {
		var e dreaming.Event
		var at string
		if err := rows.Scan(&at, (*string)(&e.From), (*string)(&e.To), &e.Actor, &e.Note); err != nil {
			return nil, err
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, e)
	}
	return out, rows.Err()
}
