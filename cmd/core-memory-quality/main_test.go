package main

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

func TestRunScoresCoreMemories(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "core.db")
	s, err := sqlitecore.Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMemory(ctx, domain.Memory{ID: "q1", Type: "fact", Content: "detailed decision content with numbers and rationale", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .6, Confidence: .8, Status: domain.MemoryActive, SourceRef: "agent://s/1"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	ro, _ := sqlitecore.OpenReadOnly(ctx, p)
	defer ro.Close()
	rep, err := run(ctx, ro, 5)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Aggregate.Memories != 1 || len(rep.Scores) != 1 {
		t.Fatalf("rep = %+v", rep)
	}
}
