package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPiSession(t *testing.T, root, fileName, sessionID, workspace string) {
	t.Helper()
	header, err := json.Marshal(map[string]any{
		"type": "session", "version": 3, "id": sessionID,
		"timestamp": "2026-12-10T08:00:00Z", "cwd": workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(map[string]any{
		"type": "message", "id": "message-1", "timestamp": "2026-12-10T08:01:00Z",
		"message": map[string]any{"role": "user", "content": "PRIVATE_TEST_CONTENT"},
	})
	if err != nil {
		t.Fatal(err)
	}
	content := append(append(append([]byte{}, header...), '\n'), record...)
	content = append(content, '\n')
	path := filepath.Join(root, fileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAuditSessionsReadsOnlySelectedWorkspace(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(t.TempDir(), "hipporamem")
	other := filepath.Join(t.TempDir(), "other-project")
	writeTestPiSession(t, root, "allowed.jsonl", "allowed-session", allowed)
	writeTestPiSession(t, root, "other.jsonl", "other-session", other)

	report, err := auditSessions(context.Background(), root, []string{allowed}, 1)
	if err != nil {
		t.Fatalf("audit selected workspace: %v", err)
	}
	if report.SessionsDiscovered != 1 || report.RecordsRead != 1 || report.EventsNormalized != 1 {
		t.Fatalf("unexpected audit counts: %+v", report)
	}
	if report.EventTypes["message.user"] != 1 {
		t.Fatalf("unexpected event types: %+v", report.EventTypes)
	}
}

func TestAuditActionDoesNotPrintSessionContentOrIdentifiers(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestPiSession(t, root, "private-session.jsonl", "private-session-id", workspace)

	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{
		"-action", "audit",
		"-pi-session-dir", root,
		"-workspace", workspace,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run read-only audit: %v; stderr=%s", err, stderr.String())
	}
	output := stdout.String()
	for _, privateValue := range []string{"PRIVATE_TEST_CONTENT", "private-session-id", "private-session.jsonl"} {
		if strings.Contains(output, privateValue) {
			t.Fatalf("audit output leaked %q: %s", privateValue, output)
		}
	}
	if !strings.Contains(output, "Sessions discovered: 1") {
		t.Fatalf("audit summary missing: %s", output)
	}
}

func TestSyncRequiresTokenBeforeCreatingDatabase(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "project")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	sessionDir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(root, "new-core.db")
	const tokenEnv = "HIPPORA_BOOTSTRAP_TEST_TOKEN"
	old, existed := os.LookupEnv(tokenEnv)
	_ = os.Unsetenv(tokenEnv)
	defer func() {
		if existed {
			_ = os.Setenv(tokenEnv, old)
		} else {
			_ = os.Unsetenv(tokenEnv)
		}
	}()

	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{
		"-action", "sync",
		"-db", dbPath,
		"-pi-session-dir", sessionDir,
		"-workspace", workspace,
		"-project-id", "test-project",
		"-llm-token-env", tokenEnv,
	}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "environment variable") {
		t.Fatalf("sync without LLM token should fail: %v", err)
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("database was created before token validation: stat error=%v", statErr)
	}
}

func TestSyncRejectsInvalidCandidateLimitBeforeDatabaseOpen(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "unused.db")
	for _, value := range []string{"0", "-1", "1001"} {
		t.Run(value, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := run(context.Background(), []string{
				"-action", "sync", "-db", dbPath, "-workspace", root,
				"-project-id", "test-project", "-max-candidates", value,
			}, &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), "max-candidates") {
				t.Fatalf("invalid max-candidates %s should fail validation: %v", value, err)
			}
			if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
				t.Fatalf("database was created before validating max-candidates: %v", statErr)
			}
		})
	}
}

func TestSyncRejectsInvalidExtractionTokenLimitBeforeDatabaseOpen(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "unused.db")
	for _, value := range []string{"0", "255", "32769"} {
		t.Run(value, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := run(context.Background(), []string{
				"-action", "sync", "-db", dbPath, "-workspace", root,
				"-project-id", "test-project", "-extraction-max-tokens", value,
			}, &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), "extraction-max-tokens") {
				t.Fatalf("invalid extraction-max-tokens %s should fail validation: %v", value, err)
			}
			if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
				t.Fatalf("database was created before validating extraction-max-tokens: %v", statErr)
			}
		})
	}
}
