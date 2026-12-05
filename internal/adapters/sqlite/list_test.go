package sqlite

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

func TestMemoryListByStatus(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// Seed three memories in different states.
	m1 := &domain.Memory{ID: domain.ID("m1"), AgentID: "a", ProjectID: "p", Content: "a1", Status: domain.StatusActive, CurrentVersion: 1}
	m2 := &domain.Memory{ID: domain.ID("m2"), AgentID: "a", ProjectID: "p", Content: "a2", Status: domain.StatusActive, CurrentVersion: 1}
	m3 := &domain.Memory{ID: domain.ID("m3"), AgentID: "a", ProjectID: "p", Content: "a3", Status: domain.StatusDeleted, CurrentVersion: 1}
	for _, m := range []*domain.Memory{m1, m2, m3} {
		if err := s.Memories().Create(ctx, m); err != nil {
			t.Fatalf("create %s: %v", m.ID, err)
		}
	}

	// Default list excludes deleted.
	all, err := s.Memories().List(ctx, domain.SearchFilter{AgentID: "a", ProjectID: "p"}, nil, 100)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("default list = %d, want 2 (deleted excluded)", len(all))
	}

	// Explicit deleted status includes deleted.
	deleted, err := s.Memories().List(ctx, domain.SearchFilter{AgentID: "a", ProjectID: "p"}, []domain.LifecycleStatus{domain.StatusDeleted}, 100)
	if err != nil {
		t.Fatalf("list deleted: %v", err)
	}
	if len(deleted) != 1 || deleted[0].Memory.ID != domain.ID("m3") {
		t.Errorf("deleted list = %v, want [m3]", deleted)
	}

	// Scope filter.
	scoped, err := s.Memories().List(ctx, domain.SearchFilter{AgentID: "a", ProjectID: "other"}, nil, 100)
	if err != nil {
		t.Fatalf("list scoped: %v", err)
	}
	if len(scoped) != 0 {
		t.Errorf("scoped list = %d, want 0", len(scoped))
	}
}
