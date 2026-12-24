package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunRejectsMissingFiles(t *testing.T) {
	if _, err := run(filepath.Join(t.TempDir(), "missing.jsonl"), filepath.Join(t.TempDir(), "missing2.jsonl")); err == nil {
		t.Fatal("missing files must error")
	}
}

func TestRunEvaluates(t *testing.T) {
	dir := t.TempDir()
	ds := filepath.Join(dir, "ds.jsonl")
	ps := filepath.Join(dir, "pred.jsonl")
	_ = os.WriteFile(ds, []byte(`{"id":"e1","event":"x","gold":[{"type":"decision","content":"Use Go."}]}`+"\n"), 0o600)
	_ = os.WriteFile(ps, []byte(`{"case_id":"e1","candidates":[{"type":"decision","content":"Use Go."}]}`+"\n"), 0o600)
	m, err := run(ds, ps)
	if err != nil {
		t.Fatal(err)
	}
	if m.Precision != 1 || m.Recall != 1 {
		t.Fatalf("m = %+v", m)
	}
}
