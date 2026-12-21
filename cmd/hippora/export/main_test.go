package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

func TestRunWritesMemoriesAndManifest(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "core.db")
	s, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMemory(ctx, domain.Memory{ID: "ex-1", Type: "fact", Content: "export content", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: domain.MemoryActive, SourceRef: "agent://src/1"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	out := filepath.Join(dir, "export")
	if err := run(ctx, db, out, false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "memories.jsonl"))
	if err != nil || len(b) == 0 {
		t.Fatalf("memories.jsonl missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "manifest.json")); err != nil {
		t.Fatal(err)
	}
}
