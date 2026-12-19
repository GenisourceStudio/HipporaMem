// Package lineage implements CON-008 Consolidation Lineage: a derived result
// (survivor/new Memory) is traceable back to the exact source Memories and the
// plan/fingerprint/operation that produced it. It stores IDs and digests only,
// never Memory content.
package lineage

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	core "hippora/internal/core/domain"
)

// Record links one derived Memory to its inputs and the producing operation.
type Record struct {
	ID             string          `json:"id"`
	DerivedMemory  core.MemoryID   `json:"derived_memory"`
	SourceMemories []core.MemoryID `json:"source_memories"`
	PlanID         string          `json:"plan_id"`
	Fingerprint    string          `json:"fingerprint"`
	OperationType  string          `json:"operation_type"`
	AppliedAt      string          `json:"applied_at,omitempty"`
}

func (r Record) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("lineage id is required")
	}
	if r.DerivedMemory == "" {
		return errors.New("derived memory id is required")
	}
	if len(r.SourceMemories) == 0 {
		return errors.New("source memories are required")
	}
	seen := map[core.MemoryID]bool{}
	for _, id := range r.SourceMemories {
		if id == "" {
			return errors.New("blank source memory id")
		}
		if seen[id] {
			return fmt.Errorf("duplicate source memory %q", id)
		}
		seen[id] = true
	}
	if r.PlanID == "" {
		return errors.New("plan id is required")
	}
	if r.Fingerprint == "" {
		return errors.New("plan fingerprint is required")
	}
	return nil
}

// Store is an append-only lineage ledger, independent of Core tables.
type Store struct {
	mu        sync.RWMutex
	byDerived map[core.MemoryID][]Record
	byID      map[string]bool
}

func NewStore() *Store {
	return &Store{byDerived: map[core.MemoryID][]Record{}, byID: map[string]bool{}}
}

func (s *Store) Append(ctx context.Context, r Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID[r.ID] {
		return fmt.Errorf("duplicate lineage id %q", r.ID)
	}
	r.SourceMemories = append([]core.MemoryID(nil), r.SourceMemories...)
	sort.Slice(r.SourceMemories, func(i, j int) bool { return r.SourceMemories[i] < r.SourceMemories[j] })
	s.byID[r.ID] = true
	s.byDerived[r.DerivedMemory] = append(s.byDerived[r.DerivedMemory], r)
	return nil
}

// ByDerived returns all lineage records for one derived Memory.
func (s *Store) ByDerived(ctx context.Context, id core.MemoryID) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]Record(nil), s.byDerived[id]...)
	for i := range out {
		out[i].SourceMemories = append([]core.MemoryID(nil), out[i].SourceMemories...)
	}
	return out, nil
}

// Build derives a lineage record from a plan fingerprint, execution result
// and the plan's pinned target IDs. Callers map their Result type to these
// explicit arguments, keeping this package domain-level.
func Build(planID, fingerprint string, action string, derived core.MemoryID, sourceMemories []core.MemoryID, appliedAt string) (Record, error) {
	r := Record{ID: planID + ":" + string(derived), DerivedMemory: derived,
		PlanID: planID, Fingerprint: fingerprint, OperationType: action, AppliedAt: appliedAt,
		SourceMemories: append([]core.MemoryID(nil), sourceMemories...)}
	if err := r.Validate(); err != nil {
		return Record{}, err
	}
	return r, nil
}

// Recorder is the narrow port the consolidation service calls after a
// successful execution so derived results remain traceable.
type Recorder interface {
	Append(context.Context, Record) error
}

var _ Recorder = (*Store)(nil)
