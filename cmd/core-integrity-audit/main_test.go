package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
)

func TestAuditOnCleanStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "core.db")
	s, err := sqlitecore.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	store, err := sqlitecore.OpenReadOnly(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rep, err := sqlitecore.AuditIntegrity(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		t.Fatalf("empty store should be ok: %+v", rep)
	}
	_ = os.Remove(path)
}
