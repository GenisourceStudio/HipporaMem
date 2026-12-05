package sqlite

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

func TestSearchExcludesSuperseded(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// Seed one active and one superseded memory with overlapping keywords.
	active := &domain.Memory{ID: domain.ID("m-active"), AgentID: "a", ProjectID: "p", Content: "项目使用 PostgreSQL 数据库", Status: domain.StatusActive, CurrentVersion: 1}
	superseded := &domain.Memory{ID: domain.ID("m-super"), AgentID: "a", ProjectID: "p", Content: "项目使用 SQLite 数据库", Status: domain.StatusSuperseded, CurrentVersion: 1}
	for _, m := range []*domain.Memory{active, superseded} {
		if err := s.Memories().Create(ctx, m); err != nil {
			t.Fatalf("create %s: %v", m.ID, err)
		}
	}

	// Default search for "SQLite" (matches the superseded memory) must return
	// nothing, because superseded is not a current state.
	res, err := s.Memories().Search(ctx, "SQLite", domain.SearchFilter{AgentID: "a", ProjectID: "p"}, 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, r := range res {
		if r.Memory.ID == domain.ID("m-super") {
			t.Errorf("superseded memory leaked into default search")
		}
	}

	// IncludeArchived brings historical states back.
	res, err = s.Memories().Search(ctx, "SQLite", domain.SearchFilter{AgentID: "a", ProjectID: "p", IncludeArchived: true}, 10)
	if err != nil {
		t.Fatalf("search archived: %v", err)
	}
	found := false
	for _, r := range res {
		if r.Memory.ID == domain.ID("m-super") {
			found = true
		}
	}
	if !found {
		t.Errorf("superseded memory should appear with IncludeArchived=true")
	}
}
