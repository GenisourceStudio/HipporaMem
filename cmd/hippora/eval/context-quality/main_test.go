package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunRejectsMissingDataset(t *testing.T) {
	if _, err := run(context.Background(), filepath.Join(t.TempDir(), "none.db"), filepath.Join(t.TempDir(), "none.jsonl"), false, "http://127.0.0.1:1", "m", 10, 0); err == nil {
		t.Fatal("missing dataset must error")
	}
}

func TestRunRejectsEmptyDataset(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(f, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(context.Background(), filepath.Join(dir, "none.db"), f, false, "http://127.0.0.1:1", "m", 10, 0); err == nil {
		t.Fatal("empty dataset must error")
	}
}
