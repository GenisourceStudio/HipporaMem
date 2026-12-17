// Package versioning implements the EXT-005 Versioning Extension: immutable
// snapshots of Memory content kept outside Core-owned tables. Core always
// reads/writes only its current state; history lives here and is keyed by
// stable Memory IDs.
package versioning

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions"
)

// Snapshot captures one version of a Memory's durable fields. It never
// contains raw Session payloads; only the Memory content and trusted metadata.
type Snapshot struct {
	ID         string            `json:"id"`
	MemoryID   domain.MemoryID   `json:"memory_id"`
	Version    int               `json:"version"`
	Type       string            `json:"type"`
	Content    string            `json:"content"`
	Importance float64           `json:"importance"`
	Confidence float64           `json:"confidence"`
	Tags       []string          `json:"tags,omitempty"`
	Entities   []string          `json:"entities,omitempty"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	SourceRef  string            `json:"source_ref,omitempty"`
	RecordedAt time.Time         `json:"recorded_at"`
	ChangeNote string            `json:"change_note,omitempty"`
}

func (s Snapshot) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return errors.New("snapshot id is required")
	}
	if s.MemoryID == "" {
		return errors.New("snapshot memory id is required")
	}
	if s.Version <= 0 {
		return errors.New("snapshot version must be positive")
	}
	if strings.TrimSpace(s.Content) == "" {
		return errors.New("snapshot content is required")
	}
	if s.RecordedAt.IsZero() {
		return errors.New("snapshot recorded_at is required")
	}
	return nil
}

// Store holds an append-only version history per Memory (EXT-005). It is
// deliberately independent of Core Storage; disabling it never blocks Core.
type Store struct {
	mu       sync.RWMutex
	byMemory map[domain.MemoryID][]Snapshot
	seenID   map[string]bool
}

func NewStore() *Store {
	return &Store{byMemory: map[domain.MemoryID][]Snapshot{}, seenID: map[string]bool{}}
}

// Append records a new version. Versions must increase strictly per Memory;
// a duplicate snapshot ID or version is rejected.
func (s *Store) Append(ctx context.Context, snap Snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := snap.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seenID[snap.ID] {
		return fmt.Errorf("duplicate snapshot id %q", snap.ID)
	}
	history := s.byMemory[snap.MemoryID]
	if len(history) > 0 {
		last := history[len(history)-1]
		if snap.Version <= last.Version {
			return fmt.Errorf("version %d must be greater than last version %d", snap.Version, last.Version)
		}
	}
	snap.Tags = append([]string(nil), snap.Tags...)
	snap.Entities = append([]string(nil), snap.Entities...)
	snap.Metadata = copyMap(snap.Metadata)
	s.byMemory[snap.MemoryID] = append(history, snap)
	s.seenID[snap.ID] = true
	return nil
}

// History returns snapshots oldest-first for a Memory.
func (s *Store) History(ctx context.Context, id domain.MemoryID) ([]Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Snapshot, 0, len(s.byMemory[id]))
	for _, snap := range s.byMemory[id] {
		snap.Tags = append([]string(nil), snap.Tags...)
		snap.Entities = append([]string(nil), snap.Entities...)
		snap.Metadata = copyMap(snap.Metadata)
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Latest returns the highest version snapshot for a Memory, or false.
func (s *Store) Latest(ctx context.Context, id domain.MemoryID) (Snapshot, bool, error) {
	history, err := s.History(ctx, id)
	if err != nil || len(history) == 0 {
		return Snapshot{}, false, err
	}
	return history[len(history)-1], true, nil
}

// RecordFromCore captures a version of a Core Memory's current state.
func (s *Store) RecordFromCore(ctx context.Context, m domain.Memory, version int, note string) error {
	return s.Append(ctx, Snapshot{
		ID: fmt.Sprintf("%s:v%d", m.ID, version), MemoryID: m.ID, Version: version,
		Type: m.Type, Content: m.Content, Importance: m.Importance, Confidence: m.Confidence,
		Tags: m.Tags, Entities: m.Entities, Metadata: m.Metadata, SourceRef: m.SourceRef,
		RecordedAt: time.Now().UTC(), ChangeNote: note,
	})
}

func copyMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Contract declares the versioning capability.
func Contract(lifecycle extensions.Lifecycle) extensions.Contract {
	return extensions.Contract{ID: "versioning", Version: "v1",
		Capabilities: []extensions.Capability{extensions.CapabilityVersioning, extensions.CapabilityCoreMemoryRead},
		Lifecycle:    lifecycle}
}
