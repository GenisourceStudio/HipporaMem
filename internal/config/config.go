// Package config loads Hippora runtime configuration from an optional YAML
// file, environment variables, and built-in defaults. The gateway (Flowrig)
// endpoint, token, and model are configurable so the model
// provider can be swapped without code changes.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the top-level runtime configuration.
type Config struct {
	Server  ServerConfig  `yaml:"server"`
	Gateway GatewayConfig `yaml:"gateway"`
	Storage StorageConfig `yaml:"storage"`
	LLM     LLMConfig     `yaml:"llm"`
	// Embedding selects the vector-embedding provider (docs 07 §6.3).
	Embedding EmbeddingConfig `yaml:"embedding"`
	// Summary controls background distillation triggers (SoMem dual-threshold).
	Summary          SummaryConfig          `yaml:"summary"`
	CoreServer       CoreServerConfig       `yaml:"core_server"`
	BackgroundWorker BackgroundWorkerConfig `yaml:"background_worker"`
}

// BackgroundWorkerConfig opts into the unified Background Worker (background
// plane: dedup / conflict / consolidation / lifecycle / index maintenance).
type BackgroundWorkerConfig struct {
	Enabled       bool                      `yaml:"enabled"`
	Interval      time.Duration             `yaml:"interval"`
	BatchSize     int                       `yaml:"batch_size"`
	Tasks         WorkerTasksConfig         `yaml:"tasks"`
	Decay         WorkerDecayConfig         `yaml:"decay"`
	Consolidation WorkerConsolidationConfig `yaml:"consolidation"`
}

type WorkerTasksConfig struct {
	Dedup         bool `yaml:"dedup"`
	Conflict      bool `yaml:"conflict"`
	Consolidation bool `yaml:"consolidation"`
	Lifecycle     bool `yaml:"lifecycle"`
	Index         bool `yaml:"index"`
	Expire        bool `yaml:"expire"`
	Decay         bool `yaml:"decay"`
}

type WorkerDecayConfig struct {
	HalfLifeDays float64 `yaml:"half_life_days"`
	Floor        float64 `yaml:"floor"`
	GraceDays    float64 `yaml:"grace_days"`
}

type WorkerConsolidationConfig struct {
	RequireApproval bool    `yaml:"require_approval"`
	MinConfidence   float64 `yaml:"min_confidence"`
	MatchLimit      int     `yaml:"match_limit"`
}

// CoreServerConfig controls the explicitly opt-in, standalone Core HTTP and MCP runtimes.
type CoreServerConfig struct {
	Enabled                bool   `yaml:"enabled"`
	Addr                   string `yaml:"addr"`
	DBPath                 string `yaml:"db_path"`
	CredentialRegistryPath string `yaml:"credential_registry"`
	// Reranker optionally enables a cross-encoder reranker after RRF fusion
	// (RET-005). Disabled by default: the Core retrieval order is unchanged.
	Reranker RerankerConfig `yaml:"reranker"`
	// VectorEnabled adds a semantic vector retrieval route (using the
	// top-level embedding provider settings) to the Core HTTP runtime.
	// Disabled by default: the runtime keeps its FTS5-only default.
	VectorEnabled bool `yaml:"vector_enabled"`
	// IntentWeighting enables the lightweight intent-weighted RRF
	// (WHY/WHEN/ENTITY/GENERAL). Disabled by default; GENERAL is equal weight.
	IntentWeighting bool `yaml:"intent_weighting"`
}

// RerankerConfig points at a local cross-encoder HTTP service
// (scripts/reranker_service.py: POST /rerank).
type RerankerConfig struct {
	Enabled        bool   `yaml:"enabled"`
	BaseURL        string `yaml:"base_url"`
	TimeoutSeconds int    `yaml:"timeout_seconds"`
	// Jev enables an LLM-backed Jev-style proposition judge (System 1) instead
	// of a cross-encoder. It screens each candidate with a typed yes/no
	// proposition and ranks by P(yes). Uses the configured Gateway model.
	Jev bool `yaml:"jev"`
	// JevWorkers bounds concurrent judgments within one wave.
	JevWorkers int `yaml:"jev_workers"`
	// JevProvider selects the judge backend: "gateway" (default) or "ollama".
	JevProvider string `yaml:"jev_provider"`
	// JevOllamaURL / JevOllamaModel configure the local Ollama judge.
	JevOllamaURL   string `yaml:"jev_ollama_url"`
	JevOllamaModel string `yaml:"jev_ollama_model"`
}

// SummaryConfig configures when pending turns are distilled into summaries.
// Mirrors SoMem's dual threshold: accumulate tokens OR go idle (docs 18 §10).
type SummaryConfig struct {
	Enabled        bool          `yaml:"enabled"`
	TokenThreshold int           `yaml:"token_threshold"`
	IdleAfter      time.Duration `yaml:"idle_after"`
	CheckInterval  time.Duration `yaml:"check_interval"`
}

// EmbeddingConfig configures the Vector Port's Embedder.
//
//   - "lexvec": the built-in local lexical baseline (no external service).
//   - "ollama": a real semantic model served by a local Ollama instance.
type EmbeddingConfig struct {
	Provider string `yaml:"provider"` // "lexvec" or "ollama"
	BaseURL  string `yaml:"base_url"` // Ollama address, provider=ollama
	Model    string `yaml:"model"`    // e.g. nomic-embed-text; Ollama manifest digest is part of the vector namespace
}

// ServerConfig controls the local Hippora HTTP API.
type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// GatewayConfig points at the Flowrig gateway used as the LLM/embedding upstream.
type GatewayConfig struct {
	BaseURL string `yaml:"base_url"`
	Token   string `yaml:"token"`
	Model   string `yaml:"model"`
}

// StorageConfig controls where the SQLite database lives.
type StorageConfig struct {
	DBPath string `yaml:"db_path"`
}

// LLMConfig holds shared LLM call settings.
type LLMConfig struct {
	Timeout    time.Duration `yaml:"timeout"`
	MaxRetries int           `yaml:"max_retries"`
}

// defaultDBPath keeps every local Agent on the same database regardless of
// the process working directory.
func userHomeDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "."
}

func defaultDBPath() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".hippora", "hippora.db")
	}
	return filepath.Join("data", "hippora.db")
}

// Default returns the built-in baseline configuration. These values are used
// when no config file (or a partial one) is supplied.
func Default() Config {
	return Config{
		Server:     ServerConfig{Addr: "127.0.0.1:8787"},
		CoreServer: CoreServerConfig{Enabled: false, Addr: "127.0.0.1:8788", DBPath: filepath.Join(userHomeDir(), ".hippora", "core.db")},
		Gateway: GatewayConfig{
			BaseURL: "http://127.0.0.1:3425",
			Token:   "",
			Model:   "auto/hy4flash-free",
		},
		Storage: StorageConfig{DBPath: defaultDBPath()},
		LLM: LLMConfig{
			Timeout:    30 * time.Second,
			MaxRetries: 3,
		},
		Embedding: EmbeddingConfig{
			Provider: "lexvec",
			BaseURL:  "http://127.0.0.1:11434",
			Model:    "nomic-embed-text",
		},
		Summary: SummaryConfig{
			Enabled:        false,
			TokenThreshold: 15000,
			IdleAfter:      time.Hour,
			CheckInterval:  time.Minute,
		},
		BackgroundWorker: BackgroundWorkerConfig{
			Enabled: true, Interval: time.Minute, BatchSize: 100,
			Tasks:         WorkerTasksConfig{Lifecycle: true, Index: true, Expire: true, Decay: true},
			Decay:         WorkerDecayConfig{HalfLifeDays: 30, Floor: 0.05, GraceDays: 7},
			Consolidation: WorkerConsolidationConfig{RequireApproval: true, MinConfidence: 0.7, MatchLimit: 10},
		},
	}
}

// Load resolves configuration using the following precedence (highest first):
//  1. --config command-line path (passed as explicitPath)
//  2. HIPPORA_CONFIG environment variable
//  3. ~/.hippora/config.yaml
//  4. built-in defaults (a missing config file is not an error)
//
// The returned path is the config file that was actually read, or "" when only
// defaults were used.
func Load(explicitPath string) (Config, string, error) {
	cfg := Default()

	path := explicitPath
	if path == "" {
		path = os.Getenv("HIPPORA_CONFIG")
	}
	if path == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			candidate := filepath.Join(home, ".hippora", "config.yaml")
			if _, err := os.Stat(candidate); err == nil {
				path = candidate
			}
		}
	}

	if path == "" {
		if token := os.Getenv("HIPPORA_GATEWAY_TOKEN"); token != "" {
			cfg.Gateway.Token = token
		}
		return cfg, "", nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, "", fmt.Errorf("read config %q: %w", path, err)
	}

	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, "", fmt.Errorf("parse config %q: %w", path, err)
	}

	// Keep gateway credentials out of configuration files when preferred.
	// This environment variable overrides the token stored in YAML.
	if token := os.Getenv("HIPPORA_GATEWAY_TOKEN"); token != "" {
		cfg.Gateway.Token = token
	}

	// Resolve relative database paths against the config file itself rather
	// than the caller's working directory. HTTP and MCP processes launched
	// from different Agent directories will therefore open the same file.
	if dbPath := strings.TrimSpace(cfg.Storage.DBPath); dbPath != "" &&
		!filepath.IsAbs(dbPath) && !strings.HasPrefix(dbPath, "file:") {
		cfg.Storage.DBPath = filepath.Clean(filepath.Join(filepath.Dir(path), dbPath))
	}

	if coreDBPath := strings.TrimSpace(cfg.CoreServer.DBPath); coreDBPath != "" {
		if coreDBPath == "~" || strings.HasPrefix(coreDBPath, "~/") {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return cfg, "", fmt.Errorf("resolve Core database home: %w", homeErr)
			}
			coreDBPath = filepath.Join(home, strings.TrimPrefix(coreDBPath, "~/"))
		}
		if !filepath.IsAbs(coreDBPath) && !strings.HasPrefix(coreDBPath, "file:") {
			coreDBPath = filepath.Join(filepath.Dir(path), coreDBPath)
		}
		cfg.CoreServer.DBPath = filepath.Clean(coreDBPath)
	}
	if registryPath := strings.TrimSpace(cfg.CoreServer.CredentialRegistryPath); registryPath != "" {
		if registryPath == "~" || strings.HasPrefix(registryPath, "~/") {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return cfg, "", fmt.Errorf("resolve credential registry home: %w", homeErr)
			}
			registryPath = filepath.Join(home, strings.TrimPrefix(registryPath, "~/"))
		}
		if !filepath.IsAbs(registryPath) {
			registryPath = filepath.Join(filepath.Dir(path), registryPath)
		}
		cfg.CoreServer.CredentialRegistryPath = filepath.Clean(registryPath)
	}

	return cfg, path, nil
}
