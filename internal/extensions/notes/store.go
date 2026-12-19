// Package notes implements the EXT-006 Notes/Wiki Extension: Markdown notes
// with links and Memory references, stored independently of Core tables. It
// never duplicates raw Session content and keeps its own lifecycle.
package notes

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

// Note is one Markdown document with stable links and Memory references.
type Note struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Markdown   string            `json:"markdown"`
	Links      []string          `json:"links,omitempty"`       // note IDs
	MemoryRefs []domain.MemoryID `json:"memory_refs,omitempty"` // stable Core Memory IDs
	Tags       []string          `json:"tags,omitempty"`
	CreatedAt  string            `json:"created_at,omitempty"`
	UpdatedAt  string            `json:"updated_at,omitempty"`
}

func (n Note) Validate() error {
	if strings.TrimSpace(n.ID) == "" {
		return errors.New("note id is required")
	}
	if strings.TrimSpace(n.Title) == "" {
		return errors.New("note title is required")
	}
	if strings.TrimSpace(n.Markdown) == "" {
		return errors.New("note markdown is required")
	}
	seen := map[string]bool{}
	for _, id := range n.Links {
		if strings.TrimSpace(id) == "" {
			return errors.New("blank note link")
		}
		if seen[id] {
			return fmt.Errorf("duplicate note link %q", id)
		}
		seen[id] = true
	}
	seenMem := map[domain.MemoryID]bool{}
	for _, id := range n.MemoryRefs {
		if id == "" {
			return errors.New("blank memory ref")
		}
		if seenMem[id] {
			return fmt.Errorf("duplicate memory ref %q", id)
		}
		seenMem[id] = true
	}
	return nil
}

// Store is a thread-safe, independent note store (no Core tables).
type Store struct {
	mu    sync.RWMutex
	notes map[string]Note
}

func NewStore() *Store { return &Store{notes: map[string]Note{}} }

func (s *Store) Put(ctx context.Context, n Note) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := n.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes[n.ID] = n
	return nil
}

func (s *Store) Get(ctx context.Context, id string) (Note, bool, error) {
	if err := ctx.Err(); err != nil {
		return Note{}, false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.notes[id]
	if ok {
		n = clone(n)
	}
	return n, ok, nil
}

func (s *Store) List(ctx context.Context) ([]Note, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.notes))
	for id := range s.notes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Note, 0, len(ids))
	for _, id := range ids {
		out = append(out, clone(s.notes[id]))
	}
	return out, nil
}

// Backlinks returns notes that link to the given note ID.
func (s *Store) Backlinks(ctx context.Context, id string) ([]Note, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Note
	for _, n := range s.notes {
		if n.ID == id {
			continue
		}
		for _, link := range n.Links {
			if link == id {
				out = append(out, clone(n))
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// NotesReferencing returns notes that reference a Core Memory ID.
func (s *Store) NotesReferencing(ctx context.Context, id domain.MemoryID) ([]Note, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Note
	for _, n := range s.notes {
		for _, ref := range n.MemoryRefs {
			if ref == id {
				out = append(out, clone(n))
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *Store) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.notes, id)
	return nil
}

func clone(n Note) Note {
	n.Links = append([]string(nil), n.Links...)
	n.MemoryRefs = append([]domain.MemoryID(nil), n.MemoryRefs...)
	n.Tags = append([]string(nil), n.Tags...)
	return n
}

// Contract declares the notes capability (EXT-006).
func Contract(lifecycle extensions.Lifecycle) extensions.Contract {
	return extensions.Contract{ID: "notes", Version: "v1",
		Capabilities: []extensions.Capability{extensions.CapabilityNotes, extensions.CapabilityCoreMemoryRead},
		Lifecycle:    lifecycle}
}
