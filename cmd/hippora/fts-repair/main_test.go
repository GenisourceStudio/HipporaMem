package main

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

func TestRebuildFTSEmptyStore(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "core.db")
	s, err := sqlitecore.Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMemory(ctx, domain.Memory{ID: "m1", Type: "fact", Content: "hello fts", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: domain.MemoryActive}); err != nil {
		t.Fatal(err)
	}
	r, err := sqlitecore.RebuildFTS(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if r.After != 1 {
		t.Fatalf("after = %d", r.After)
	}
	s.Close()
}
