// Package dreaming implements the EXT-008 Dreaming Extension: background
// organization suggestions that are reviewable, pausable and rollbackable.
// It produces proposals only; applying a proposal is a separate, explicit
// consolidation action. No raw Session content is stored here.
package dreaming

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Status is the lifecycle state of a Dreaming proposal.
type Status string

const (
	StatusProposed   Status = "proposed"
	StatusPaused     Status = "paused"
	StatusApproved   Status = "approved"
	StatusRejected   Status = "rejected"
	StatusApplied    Status = "applied"
	StatusRolledBack Status = "rolled_back"
)

// Proposal is one organization suggestion (e.g. merge duplicates, relate
// memories). It references stable IDs only and carries a rationale summary.
type Proposal struct {
	ID        string    `json:"id"`
	ScopeID   string    `json:"scope_id"`
	Kind      string    `json:"kind"`       // merge | relate | refine | prune
	TargetIDs []string  `json:"target_ids"` // stable Memory IDs
	Rationale string    `json:"rationale"`  // short, no raw content
	Status    Status    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Reviewer  string    `json:"reviewer,omitempty"`
	Note      string    `json:"note,omitempty"`
}

func (p Proposal) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("proposal id is required")
	}
	if strings.TrimSpace(p.ScopeID) == "" {
		return errors.New("proposal scope id is required")
	}
	switch p.Kind {
	case "merge", "relate", "refine", "prune":
	default:
		return fmt.Errorf("invalid proposal kind %q", p.Kind)
	}
	if len(p.TargetIDs) == 0 {
		return errors.New("proposal target ids are required")
	}
	seen := map[string]bool{}
	for _, id := range p.TargetIDs {
		if strings.TrimSpace(id) == "" {
			return errors.New("blank target id")
		}
		if seen[id] {
			return fmt.Errorf("duplicate target id %q", id)
		}
		seen[id] = true
	}
	if strings.TrimSpace(p.Rationale) == "" {
		return errors.New("proposal rationale is required")
	}
	if len(p.Rationale) > 500 {
		return errors.New("rationale too long: no raw Session content")
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.IsZero() {
		return errors.New("proposal timestamps are required")
	}
	return nil
}

// Store holds proposals with an append-only event log for rollback/review.
type Store struct {
	mu        sync.RWMutex
	proposals map[string]Proposal
	events    map[string][]Event
}

// Event records a status transition for audit.
type Event struct {
	At    time.Time `json:"at"`
	From  Status    `json:"from,omitempty"`
	To    Status    `json:"to"`
	Actor string    `json:"actor,omitempty"`
	Note  string    `json:"note,omitempty"`
}

func NewStore() *Store { return &Store{proposals: map[string]Proposal{}, events: map[string][]Event{}} }

func (s *Store) Propose(ctx context.Context, p Proposal) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.Status = StatusProposed
	p.CreatedAt = time.Now().UTC()
	p.UpdatedAt = p.CreatedAt
	if err := p.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.proposals[p.ID]; exists {
		return fmt.Errorf("duplicate proposal id %q", p.ID)
	}
	s.proposals[p.ID] = p
	s.events[p.ID] = []Event{{At: p.CreatedAt, To: StatusProposed}}
	return nil
}

var allowedTransitions = map[Status][]Status{
	StatusProposed:   {StatusPaused, StatusApproved, StatusRejected},
	StatusPaused:     {StatusProposed, StatusRejected},
	StatusApproved:   {StatusApplied, StatusRolledBack},
	StatusRejected:   {},
	StatusApplied:    {StatusRolledBack},
	StatusRolledBack: {},
}

// Transition applies a reviewed status change. Invalid transitions are rejected.
func (s *Store) Transition(ctx context.Context, id string, to Status, actor, note string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.proposals[id]
	if !ok {
		return fmt.Errorf("unknown proposal %q", id)
	}
	allowed := false
	for _, candidate := range allowedTransitions[p.Status] {
		if candidate == to {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("illegal transition %s -> %s", p.Status, to)
	}
	from := p.Status
	p.Status = to
	p.UpdatedAt = time.Now().UTC()
	p.Reviewer = actor
	p.Note = note
	s.proposals[id] = p
	s.events[id] = append(s.events[id], Event{At: p.UpdatedAt, From: from, To: to, Actor: actor, Note: note})
	return nil
}

func (s *Store) Get(ctx context.Context, id string) (Proposal, bool, error) {
	if err := ctx.Err(); err != nil {
		return Proposal{}, false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.proposals[id]
	return p, ok, nil
}

func (s *Store) List(ctx context.Context, status Status) ([]Proposal, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Proposal
	for _, p := range s.proposals {
		if status == "" || p.Status == status {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *Store) Events(ctx context.Context, id string) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Event(nil), s.events[id]...), nil
}
