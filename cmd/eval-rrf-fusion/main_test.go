package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunRejectsMissingDataset(t *testing.T) {
	if _, err := run(t.Context(), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.jsonl"), 10, "http://127.0.0.1:1", "m"); err == nil {
		t.Fatal("missing dataset must error")
	}
}

func TestMainFlagsRequireDBAndDataset(t *testing.T) {
	// Args parsing sanity: an empty invocation must exit; here verify the
	// dataset file path is validated by run rather than silently accepted.
	dir := t.TempDir()
	f := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(f, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t.Context(), filepath.Join(dir, "no.db"), f, 10, "http://127.0.0.1:1", "m"); err == nil {
		t.Fatal("empty dataset must error")
	}
}
