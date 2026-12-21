package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefault(t *testing.T) {
	cfg := Default()
	if cfg.Server.Addr != "127.0.0.1:8787" {
		t.Errorf("server addr = %q", cfg.Server.Addr)
	}
	if cfg.Gateway.BaseURL != "http://127.0.0.1:3425" {
		t.Errorf("gateway base url = %q", cfg.Gateway.BaseURL)
	}
	if cfg.Gateway.Model != "auto/hy4flash-free" {
		t.Errorf("gateway model = %q", cfg.Gateway.Model)
	}
	if cfg.Gateway.Token != "" {
		t.Errorf("default gateway token must be empty, got %q", cfg.Gateway.Token)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".hippora", "hippora.db"); cfg.Storage.DBPath != want {
		t.Errorf("database path = %q, want %q", cfg.Storage.DBPath, want)
	}
	if cfg.LLM.Timeout != 30*time.Second {
		t.Errorf("llm timeout = %v", cfg.LLM.Timeout)
	}
	if cfg.LLM.MaxRetries != 3 {
		t.Errorf("llm max retries = %d", cfg.LLM.MaxRetries)
	}
}

func TestLoadMissingExplicitFileErrors(t *testing.T) {
	// An explicitly specified path (--config) that does not exist must error,
	// so the user notices a typo rather than silently running with defaults.
	_, _, err := Load("/nonexistent/path/config.yaml")
	if err == nil {
		t.Fatal("expected error for missing explicit config path")
	}
}

func TestLoadNoConfigUsesDefaults(t *testing.T) {
	// With no explicit path, no env var, and no ~/.hippora/config.yaml, Load
	// must return defaults without error.
	old := os.Getenv("HIPPORA_CONFIG")
	_ = os.Unsetenv("HIPPORA_CONFIG")
	defer func() { _ = os.Setenv("HIPPORA_CONFIG", old) }()

	// Point HOME at an empty temp dir so ~/.hippora/config.yaml is absent.
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	cfg, path, err := Load("")
	if err != nil {
		t.Fatalf("load with no config should not error, got %v", err)
	}
	if path != "" {
		t.Errorf("path = %q, want empty", path)
	}
	if cfg.Server.Addr != "127.0.0.1:8787" {
		t.Errorf("expected default addr, got %q", cfg.Server.Addr)
	}
	if want := filepath.Join(dir, ".hippora", "hippora.db"); cfg.Storage.DBPath != want {
		t.Errorf("default database path = %q, want %q", cfg.Storage.DBPath, want)
	}
}

func TestGatewayTokenEnvironmentWorksWithoutConfigFile(t *testing.T) {
	t.Setenv("HIPPORA_CONFIG", "")
	t.Setenv("HIPPORA_GATEWAY_TOKEN", "token-from-env")
	t.Setenv("HOME", t.TempDir())

	cfg, path, err := Load("")
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if path != "" {
		t.Fatalf("config path = %q, want empty", path)
	}
	if cfg.Gateway.Token != "token-from-env" {
		t.Fatalf("gateway token = %q, want environment value", cfg.Gateway.Token)
	}
}

func TestLoadYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
server:
  addr: "127.0.0.1:9999"
gateway:
  base_url: "http://example.com:1234"
  token: "secret"
  model: "my-model"
storage:
  db_path: "/tmp/x.db"
llm:
  timeout: "10s"
  max_retries: 5
embedding:
  provider: "ollama"
  base_url: "http://127.0.0.1:11434"
  model: "nomic-embed-text"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, usedPath, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if usedPath != path {
		t.Errorf("used path = %q, want %q", usedPath, path)
	}
	if cfg.Server.Addr != "127.0.0.1:9999" {
		t.Errorf("addr = %q", cfg.Server.Addr)
	}
	if cfg.Gateway.BaseURL != "http://example.com:1234" {
		t.Errorf("base url = %q", cfg.Gateway.BaseURL)
	}
	if cfg.LLM.Timeout != 10*time.Second {
		t.Errorf("timeout = %v", cfg.LLM.Timeout)
	}
	if cfg.LLM.MaxRetries != 5 {
		t.Errorf("max retries = %d", cfg.LLM.MaxRetries)
	}
	if cfg.Embedding.Provider != "ollama" {
		t.Errorf("embedding provider = %q, want ollama", cfg.Embedding.Provider)
	}
}

func TestLoadRelativeDBPathUsesConfigDirectory(t *testing.T) {
	configDir := t.TempDir()
	path := filepath.Join(configDir, "config.yaml")
	content := `storage:
  db_path: "./data/hippora.db"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	want := filepath.Join(configDir, "data", "hippora.db")
	if cfg.Storage.DBPath != want {
		t.Fatalf("database path = %q, want %q", cfg.Storage.DBPath, want)
	}
}

func TestLoadEnvVar(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "env-config.yaml")
	content := `server:
  addr: "127.0.0.1:7777"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HIPPORA_CONFIG", path)
	cfg, _, err := Load("")
	if err != nil {
		t.Fatalf("load via env: %v", err)
	}
	if cfg.Server.Addr != "127.0.0.1:7777" {
		t.Errorf("addr = %q, want from env config", cfg.Server.Addr)
	}
}

func TestGatewayTokenEnvironmentOverridesConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `gateway:
  token: "token-from-file"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HIPPORA_GATEWAY_TOKEN", "token-from-env")

	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Gateway.Token != "token-from-env" {
		t.Fatalf("gateway token = %q, want environment override", cfg.Gateway.Token)
	}
}

func TestLoadExplicitOverridesEnv(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "env.yaml")
	explicitPath := filepath.Join(dir, "explicit.yaml")

	_ = os.WriteFile(envPath, []byte(`server:
  addr: "127.0.0.1:1111"
`), 0o600)
	_ = os.WriteFile(explicitPath, []byte(`server:
  addr: "127.0.0.1:2222"
`), 0o600)

	t.Setenv("HIPPORA_CONFIG", envPath)
	cfg, _, err := Load(explicitPath)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Server.Addr != "127.0.0.1:2222" {
		t.Errorf("addr = %q, want explicit path to win", cfg.Server.Addr)
	}
}

func TestCoreServerDefaultsDisabled(t *testing.T) {
	cfg := Default()
	if cfg.CoreServer.Enabled {
		t.Fatal("Core server must be opt-in by default")
	}
	if cfg.CoreServer.Addr != "127.0.0.1:8788" {
		t.Fatalf("Core addr=%q", cfg.CoreServer.Addr)
	}
	if cfg.CoreServer.DBPath == "" {
		t.Fatal("Core database path should have a default")
	}
	if cfg.CoreServer.CredentialRegistryPath != "" {
		t.Fatal("credential registry must require explicit configuration")
	}
}

func TestLoadCoreServerPathsRelativeToConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `core_server:
  enabled: true
  addr: "127.0.0.1:9876"
  db_path: "./data/core.db"
  credential_registry: "./secrets/agents.json"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !cfg.CoreServer.Enabled {
		t.Fatal("Core server enabled setting was not loaded")
	}
	if cfg.CoreServer.Addr != "127.0.0.1:9876" {
		t.Fatalf("addr=%q", cfg.CoreServer.Addr)
	}
	if want := filepath.Join(dir, "data", "core.db"); cfg.CoreServer.DBPath != want {
		t.Fatalf("db path=%q, want %q", cfg.CoreServer.DBPath, want)
	}
	if want := filepath.Join(dir, "secrets", "agents.json"); cfg.CoreServer.CredentialRegistryPath != want {
		t.Fatalf("registry path=%q, want %q", cfg.CoreServer.CredentialRegistryPath, want)
	}
}

func TestLoadCoreServerExpandsHomeRegistryPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("core_server:\n  credential_registry: \"~/.hippora/agents.json\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if want := filepath.Join(home, ".hippora", "agents.json"); cfg.CoreServer.CredentialRegistryPath != want {
		t.Fatalf("registry path=%q, want %q", cfg.CoreServer.CredentialRegistryPath, want)
	}
}

func TestLoadCoreServerExpandsHomeDatabasePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("core_server:\n  db_path: \"~/.hippora/core.db\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if want := filepath.Join(home, ".hippora", "core.db"); cfg.CoreServer.DBPath != want {
		t.Fatalf("Core database path=%q, want %q", cfg.CoreServer.DBPath, want)
	}
}

func TestDefaultBackgroundWorkerEnabled(t *testing.T) {
	cfg := Default()
	if !cfg.BackgroundWorker.Enabled {
		t.Fatal("background worker must be enabled by default")
	}
	if !cfg.BackgroundWorker.Tasks.Lifecycle || !cfg.BackgroundWorker.Tasks.Index ||
		!cfg.BackgroundWorker.Tasks.Expire || !cfg.BackgroundWorker.Tasks.Decay {
		t.Fatalf("default tasks not enabled: %+v", cfg.BackgroundWorker.Tasks)
	}
	if cfg.BackgroundWorker.Interval <= 0 || cfg.BackgroundWorker.BatchSize <= 0 {
		t.Fatalf("invalid worker defaults: %+v", cfg.BackgroundWorker)
	}
}
