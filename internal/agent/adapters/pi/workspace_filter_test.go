package pi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeWorkspaceSession(t *testing.T, root, name, sessionID, workspace string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	header, err := json.Marshal(map[string]any{
		"type": "session",
		"version": 3,
		"id": sessionID,
		"timestamp": "2026-12-10T08:00:00Z",
		"cwd": workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(header, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverFiltersByExactWorkspaceAllowlist(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(t.TempDir(), "allowed")
	other := filepath.Join(t.TempDir(), "other")
	writeWorkspaceSession(t, root, "allowed.jsonl", "allowed-session", allowed)
	writeWorkspaceSession(t, root, "other.jsonl", "other-session", other)

	adapter, err := New(Options{SessionDir: root, WorkspacePaths: []string{allowed}})
	if err != nil {
		t.Fatalf("create filtered Pi adapter: %v", err)
	}
	sessions, err := adapter.Discover(context.Background())
	if err != nil {
		t.Fatalf("discover filtered Pi sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].SessionID != "allowed-session" {
		t.Fatalf("workspace filter returned unexpected sessions: %+v", sessions)
	}
}

func TestNewRejectsRelativeWorkspaceAllowlistPath(t *testing.T) {
	_, err := New(Options{SessionDir: t.TempDir(), WorkspacePaths: []string{"relative/project"}})
	if err == nil {
		t.Fatal("relative workspace allowlist path should be rejected")
	}
}
