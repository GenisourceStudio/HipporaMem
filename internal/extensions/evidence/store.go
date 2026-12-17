// Package evidence implements the EXT-004 Evidence Extension: it manages
// evidence pointers (references + credibility) for Core Memories without
// copying raw Session content. It owns its own data model and is registered as
// a static extension with its own migrations.
package evidence

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"hippora/internal/core/domain"
	"hippora/internal/extensions"
)

// Credibility is a 0..1 score for an evidence record.
type Credibility float64

// Record is one evidence pointer. Content is a short, non-raw excerpt or
// label — never a copy of the source Session payload.
type Record struct {
	ID          string          `json:"id"`
	MemoryID    domain.MemoryID `json:"memory_id"`
	SourceRef   string          `json:"source_ref"`
	Excerpt     string          `json:"excerpt,omitempty"`
	Role        string          `json:"role,omitempty"` // supports | contradicts | context
	Credibility Credibility     `json:"credibility"`
}

func (r Record) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("evidence id is required")
	}
	if r.MemoryID == "" {
		return errors.New("evidence memory id is required")
	}
	if strings.TrimSpace(r.SourceRef) == "" {
		return errors.New("evidence source ref is required")
	}
	if r.Role != "" && r.Role != "supports" && r.Role != "contradicts" && r.Role != "context" {
		return fmt.Errorf("invalid evidence role %q", r.Role)
	}
	if r.Credibility < 0 || r.Credibility > 1 {
		return errors.New("credibility must be within [0,1]")
	}
	if len(r.Excerpt) > 200 {
		return errors.New("evidence excerpt too long: raw Session content must not be copied")
	}
	return nil
}

// Store is an isolated, thread-safe evidence store (no Core tables).
type Store struct {
	mu       sync.RWMutex
	records  map[string]Record
	byMemory map[domain.MemoryID][]string
}

func NewStore() *Store {
	return &Store{records: map[string]Record{}, byMemory: map[domain.MemoryID][]string{}}
}

func (s *Store) Put(ctx context.Context, r Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.records[r.ID]; ok && existing == r {
		return nil
	}
	s.records[r.ID] = r
	s.byMemory[r.MemoryID] = append(s.byMemory[r.MemoryID], r.ID)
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

func (s *Store) ListByMemory(ctx context.Context, id domain.MemoryID) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := append([]string(nil), s.byMemory[id]...)
	sort.Strings(ids)
	out := make([]Record, 0, len(ids))
	for _, eid := range ids {
		out = append(out, s.records[eid])
	}
	return out, nil
}

func (s *Store) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok {
		return nil
	}
	delete(s.records, id)
	ids := s.byMemory[r.MemoryID]
	for i, eid := range ids {
		if eid == id {
			s.byMemory[r.MemoryID] = append(ids[:i], ids[i+1:]...)
			break
		}
	}
	return nil
}

// Contract is the static extension contract for the evidence extension.
func Contract(lifecycle extensions.Lifecycle) extensions.Contract {
	return extensions.Contract{
		ID: "evidence", Version: "v1",
		Capabilities: []extensions.Capability{extensions.CapabilityEvidence, extensions.CapabilityCoreMemoryRead},
		Lifecycle:    lifecycle,
	}
}
