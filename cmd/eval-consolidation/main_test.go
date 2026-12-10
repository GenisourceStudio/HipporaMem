package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadAnnotationsJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "annotations.jsonl")
	data := "{\"case_id\":\"case-1\",\"annotator_id\":\"a\",\"expected_action\":\"noop\",\"annotated_at\":\"2026-12-11T00:00:00Z\"}\\n" +
		"{\"case_id\":\"case-1\",\"annotator_id\":\"b\",\"expected_action\":\"noop\",\"annotated_at\":\"2026-12-11T00:01:00Z\"}\\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil { t.Fatal(err) }
	items, err := readAnnotations(path)
	if err != nil { t.Fatal(err) }
	if len(items) != 2 || items[0].AnnotatorID != "a" || items[1].CaseID != "case-1" {
		t.Fatalf("unexpected annotations: %+v", items)
	}
}

func TestReadAnnotationsRejectsMalformedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "annotations.jsonl")
	if err := os.WriteFile(path, []byte("{not-json}\\n"), 0o600); err != nil { t.Fatal(err) }
	if _, err := readAnnotations(path); err == nil { t.Fatal("expected malformed JSONL to fail") }
}

func TestReadAdjudicationsJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adjudications.json")
	if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil { t.Fatal(err) }
	items, err := readAdjudications(path)
	if err != nil { t.Fatal(err) }
	if len(items) != 0 { t.Fatalf("expected empty adjudication set, got %d", len(items)) }
	if items, err := readAdjudications(""); err != nil || len(items) != 0 {
		t.Fatalf("empty path should produce no adjudications: items=%v err=%v", items, err)
	}
}

func TestReadAdjudicationsRejectsNonArray(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adjudications.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil { t.Fatal(err) }
	if _, err := readAdjudications(path); err == nil { t.Fatal("expected non-array adjudications to fail") }
}
