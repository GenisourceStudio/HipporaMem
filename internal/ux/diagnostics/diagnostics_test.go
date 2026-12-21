package diagnostics

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

func fixture(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "core.db")
	s, err := sqlitecore.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	secretDir := filepath.Join(dir, "secrets")
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(secretDir, "agents.json")
	if _, err := httpapi.ProvisionCredential(registry, "diag-agent", []domain.Scope{{Type: domain.ScopePersonal}}, nil); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: %q
  credential_registry: %q
storage:
  db_path: %q
gateway:
  base_url: "http://127.0.0.1:3425"
  token: "unit-test-token"
  model: "auto/hy4flash-free"
embedding:
  provider: lexvec
`, dbPath, registry, filepath.Join(dir, "legacy.db"))
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfgPath, dbPath, registry
}

func hash(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestRunValidatesPrerequisitesWithoutNetworkOrWrites(t *testing.T) {
	cfgPath, dbPath, registry := fixture(t)
	beforeDB, beforeCfg, beforeReg := hash(t, dbPath), hash(t, cfgPath), hash(t, registry)

	rep, err := Run(context.Background(), cfgPath, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.Failures != 0 {
		t.Fatalf("report = %+v", rep)
	}
	statuses := map[string]Check{}
	for _, c := range rep.Checks {
		statuses[c.Name] = c
	}
	if statuses["core_database"].Status != StatusOK || !strings.Contains(statuses["core_database"].Detail, "schema_version=10") {
		t.Fatalf("core database check = %+v", statuses["core_database"])
	}
	if statuses["credential_registry"].Status != StatusOK {
		t.Fatalf("credential registry check = %+v", statuses["credential_registry"])
	}
	if statuses["extensions"].Status != StatusOK || !strings.Contains(statuses["extensions"].Detail, "evidence") {
		t.Fatalf("extensions check = %+v", statuses["extensions"])
	}
	if statuses["network_probes"].Status != StatusSkipped {
		t.Fatalf("network probe must be skipped by default: %+v", statuses["network_probes"])
	}

	if got := hash(t, dbPath); got != beforeDB {
		t.Fatal("diagnostics mutated the Core database")
	}
	if got := hash(t, cfgPath); got != beforeCfg {
		t.Fatal("diagnostics mutated the config file")
	}
	if got := hash(t, registry); got != beforeReg {
		t.Fatal("diagnostics mutated the credential registry")
	}
}

func TestRunHandlesMalformedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(path, []byte(":\n\tbad: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK || rep.Failures == 0 || rep.Checks[0].Name != "config_load" {
		t.Fatalf("malformed config report = %+v", rep)
	}
}
