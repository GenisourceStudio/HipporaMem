package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

func coreMCPProcessFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	registryDir := filepath.Join(dir, "private")
	if err := os.Mkdir(registryDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(registryDir, "agents.json")
	scope := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "process-lifecycle-agent", []domain.Scope{scope}, []domain.Scope{scope})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.yaml")
	config := "core_server:\n  enabled: true\n  addr: \"127.0.0.1:8788\"\n  db_path: \"./core.db\"\n  credential_registry: \"./private/agents.json\"\n"
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return configPath, token
}

func TestRunCoreMCPExitsCleanlyOnStdioEOFAndClosesRuntime(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", token)
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("run on clean EOF: %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("EOF should not produce protocol output, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Core MCP ready on stdio") {
		t.Fatalf("startup log missing from stderr: %q", stderr.String())
	}

	// Reopening the same database proves the runtime released its SQLite handle.
	dbPath := filepath.Join(filepath.Dir(configPath), "core.db")
	reopened, err := os.OpenFile(dbPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("database should remain available after shutdown: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunCoreMCPReturnsTransportFailureAndStillClosesRuntime(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", token)
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}"), &stdout, &stderr)
	if !errors.Is(err, os.ErrInvalid) && (err == nil || !strings.Contains(err.Error(), "unexpected EOF")) {
		t.Fatalf("run error=%v, want truncated stdio transport error", err)
	}

	// A second open succeeds only if the deferred runtime cleanup ran.
	dbPath := filepath.Join(filepath.Dir(configPath), "core.db")
	reopened, openErr := os.OpenFile(dbPath, os.O_RDWR, 0)
	if openErr != nil {
		t.Fatalf("database unavailable after transport failure: %v", openErr)
	}
	if closeErr := reopened.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestRunCoreMCPRejectsMissingTokenBeforeOpeningRuntime(t *testing.T) {
	configPath, _ := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", "")
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "HIPPORA_AGENT_TOKEN is required") {
		t.Fatalf("run error=%v, want missing token error", err)
	}
	if strings.Contains(stderr.String(), "Core MCP ready on stdio") {
		t.Fatalf("server reported ready without credentials: %q", stderr.String())
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(configPath), "core.db")); !os.IsNotExist(statErr) {
		t.Fatalf("runtime database should not be opened before token validation, stat error=%v", statErr)
	}
}
