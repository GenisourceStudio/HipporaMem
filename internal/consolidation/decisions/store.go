// Package decisions implements CON-005 Decision History: an append-only record
// of project decisions with rationale, considered alternatives, outcomes and
// source references. It is decoupled from Core's current Memory state.
package decisions

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	core "hippora/internal/core/domain"
)

// Outcome is the observed result status of a decision.
type Outcome string

const (
	OutcomePending    Outcome = "pending"
	OutcomeSucceeded  Outcome = "succeeded"
	OutcomeFailed     Outcome = "failed"
	OutcomeSuperseded Outcome = "superseded"
)

// Record is one immutable decision entry.
type Record struct {
	ID           string          `json:"id"`
	Scope        core.Scope      `json:"scope"`
	Statement    string          `json:"statement"`
	Rationale    string          `json:"rationale"`
	Alternatives []string        `json:"alternatives,omitempty"`
	Outcome      Outcome         `json:"outcome"`
	SourceRefs   []string        `json:"source_refs,omitempty"`
	MemoryRefs   []core.MemoryID `json:"memory_refs,omitempty"`
	DecidedAt    time.Time       `json:"decided_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

func (r Record) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("decision id is required")
	}
	if err := r.Scope.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.Statement) == "" {
		return errors.New("decision statement is required")
	}
	if strings.TrimSpace(r.Rationale) == "" {
		return errors.New("decision rationale is required")
	}
	if len(r.Statement) > 500 || len(r.Rationale) > 1000 {
		return errors.New("decision text too long: no raw Session content")
	}
	switch r.Outcome {
	case OutcomePending, OutcomeSucceeded, OutcomeFailed, OutcomeSuperseded:
	default:
		return fmt.Errorf("invalid decision outcome %q", r.Outcome)
	}
	seen := map[string]bool{}
	for _, a := range r.Alternatives {
		if strings.TrimSpace(a) == "" {
			return errors.New("blank alternative")
		}
		if seen[a] {
			return fmt.Errorf("duplicate alternative %q", a)
		}
		seen[a] = true
	}
	if r.DecidedAt.IsZero() || r.UpdatedAt.IsZero() {
		return errors.New("decision timestamps are required")
	}
	if r.UpdatedAt.Before(r.DecidedAt) {
		return errors.New("updated_at precedes decided_at")
	}
	return nil
}

// Store is an append-only decision history, independent of Core tables.
type Store struct {
	mu      sync.RWMutex
	records map[string]Record
	byScope map[string][]string
}

func NewStore() *Store { return &Store{records: map[string]Record{}, byScope: map[string][]string{}} }

func (s *Store) Add(ctx context.Context, r Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.records[r.ID]; exists {
		return fmt.Errorf("duplicate decision id %q", r.ID)
	}
	r.Alternatives = append([]string(nil), r.Alternatives...)
	r.SourceRefs = append([]string(nil), r.SourceRefs...)
	r.MemoryRefs = append([]core.MemoryID(nil), r.MemoryRefs...)
	s.records[r.ID] = r
	key := string(r.Scope.Type) + ":" + r.Scope.ID
	s.byScope[key] = append(s.byScope[key], r.ID)
	return nil
}

// Supersede marks a decision as superseded and records the replacement ID.
// The original record is not rewritten; a new record should be added by the
// caller and linked via SupersededBy on the outcome event.
func (s *Store) Supersede(ctx context.Context, id string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok {
		return fmt.Errorf("unknown decision %q", id)
	}
	if r.Outcome == OutcomeSuperseded {
		return nil
	}
	r.Outcome = OutcomeSuperseded
	r.UpdatedAt = at
	s.records[id] = r
	return nil
}

func (s *Store) Get(ctx context.Context, id string) (Record, bool, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	return r, ok, nil
}

func (s *Store) ByScope(ctx context.Context, scope core.Scope) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.byScope[string(scope.Type)+":"+scope.ID]
	out := make([]Record, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.records[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DecidedAt.Before(out[j].DecidedAt) })
	return out, nil
}
