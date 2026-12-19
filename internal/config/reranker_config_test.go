package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRerankerConfigBlock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "/tmp/core.db"
  credential_registry: "/tmp/agents.json"
  vector_enabled: true
  reranker:
    enabled: true
    base_url: "http://127.0.0.1:8765"
    timeout_seconds: 60
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.CoreServer.Reranker.Enabled || cfg.CoreServer.Reranker.BaseURL != "http://127.0.0.1:8765" || cfg.CoreServer.Reranker.TimeoutSeconds != 60 {
		t.Fatalf("reranker config = %+v", cfg.CoreServer.Reranker)
	}
	if cfg.CoreServer.Reranker.Enabled == false {
		t.Fatal("reranker enabled lost")
	}
}
