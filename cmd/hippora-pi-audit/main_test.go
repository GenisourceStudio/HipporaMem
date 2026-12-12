package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditReadsPiSessionsIncrementallyWithoutChangingSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	content := "{\"type\":\"session\",\"version\":3,\"id\":\"audit-session\",\"timestamp\":\"2026-12-12T00:00:00Z\",\"cwd\":\"/workspace/project\"}\n" +
		"{\"type\":\"message\",\"id\":\"m1\",\"timestamp\":\"2026-12-12T00:01:00Z\",\"message\":{\"role\":\"user\",\"content\":\"first\"}}\n" +
		"{\"type\":\"message\",\"id\":\"m2\",\"timestamp\":\"2026-12-12T00:02:00Z\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"second\"}]}}\n" +
		"{\"type\":\"message\",\"id\":\"m3\",\"timestamp\":\"2026-12-12T00:03:00Z\",\"message\":{\"role\":\"user\",\"content\":\"third\"}}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	got, err := audit(context.Background(), dir, 1)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if got.SessionsDiscovered != 1 || got.RecordsRead != 3 || got.EventsNormalized != 3 {
		t.Fatalf("unexpected report: %+v", got)
	}
	if got.EventTypes["message.user"] != 2 || got.EventTypes["message.assistant"] != 1 {
		t.Fatalf("unexpected event type counts: %+v", got.EventTypes)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	afterBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() || !equalBytes(beforeBytes, afterBytes) {
		t.Fatal("read-only audit changed the source session file")
	}
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
