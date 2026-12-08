// Package config loads Hippora runtime configuration from an optional YAML
// file, environment variables, and built-in defaults. The gateway (Flowrig)
// endpoint, token, protocol, and model are all configurable so the model
// provider can be swapped without code changes.
package config

import (
	"fmt"
	"os"
	"path/filepath"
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
	Summary SummaryConfig `yaml:"summary"`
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
	Model    string `yaml:"model"`    // e.g. nomic-embed-text
}

// ServerConfig controls the local Hippora HTTP API.
type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// GatewayConfig points at the Flowrig gateway used as the LLM/embedding upstream.
type GatewayConfig struct {
	BaseURL  string `yaml:"base_url"`
	Token    string `yaml:"token"`
	Protocol string `yaml:"protocol"` // "anthropic" (/v1/messages) or "openai" (/v1/chat/completions)
	Model    string `yaml:"model"`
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

// Default returns the built-in baseline configuration. These values are used
// when no config file (or a partial one) is supplied.
func Default() Config {
	return Config{
		Server: ServerConfig{Addr: "127.0.0.1:8787"},
		Gateway: GatewayConfig{
			BaseURL:  "http://127.0.0.1:3425",
			Token:    "magpie",
			Protocol: "anthropic",
			Model:    "auto/hy4flash-free",
		},
		Storage: StorageConfig{DBPath: "./data/hippora.db"},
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
		return cfg, "", nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, "", fmt.Errorf("read config %q: %w", path, err)
	}

	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, "", fmt.Errorf("parse config %q: %w", path, err)
	}

	return cfg, path, nil
}
