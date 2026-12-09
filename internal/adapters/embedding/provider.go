// Package embedding selects a supported local embedding provider and its
// in-memory vector index from runtime configuration.
package embedding

import (
	"fmt"
	"strings"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/config"
	"hippora/internal/storage"
)

// New constructs the configured embedder and matching vector index.
func New(cfg config.EmbeddingConfig, timeout time.Duration) (storage.Embedder, storage.VectorIndex, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "", "lexvec":
		embedder := lexvec.NewEmbedder()
		return embedder, lexvec.NewIndex(), nil
	case "ollama":
		embedder := ollama.NewEmbedder(ollama.Options{
			BaseURL: cfg.BaseURL,
			Model:   cfg.Model,
			Timeout: timeout,
		})
		return embedder, ollama.NewIndex(), nil
	default:
		return nil, nil, fmt.Errorf("unsupported embedding provider %q (supported: lexvec, ollama)", cfg.Provider)
	}
}
