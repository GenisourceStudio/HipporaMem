package coreruntime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/storage"
)

// VectorOptions configures an optional semantic vector retrieval route for the
// standalone Core HTTP runtime (parity with bootstrap.Open's embedding config).
type VectorOptions struct {
	Provider string // "ollama" or "lexvec"
	BaseURL  string
	Model    string
	Timeout  time.Duration
}

func (v VectorOptions) enabled() bool { return strings.TrimSpace(v.Provider) != "" }

func (v VectorOptions) validate() error {
	switch strings.ToLower(strings.TrimSpace(v.Provider)) {
	case "", "ollama", "lexvec":
		return nil
	default:
		return fmt.Errorf("unsupported embedding provider %q (supported: lexvec, ollama)", v.Provider)
	}
}

// openVectorRoute builds the sqlitevector index and vectorroute adapter for the
// given database path. The caller must close the returned index.
func openVectorRoute(ctx context.Context, dbPath string, v VectorOptions, core *sqlitecore.Store) (*sqlitevector.Index, *vectorroute.Adapter, error) {
	if err := v.validate(); err != nil {
		return nil, nil, err
	}
	var provider interface {
		storage.Embedder
		storage.VectorCodec
	}
	switch strings.ToLower(strings.TrimSpace(v.Provider)) {
	case "lexvec":
		provider = lexvec.NewEmbedder()
	case "ollama":
		e := ollama.NewEmbedder(ollama.Options{BaseURL: v.BaseURL, Model: v.Model, Timeout: v.Timeout})
		if err := e.Initialize(ctx); err != nil {
			return nil, nil, fmt.Errorf("initialize Ollama embedding identity: %w", err)
		}
		provider = e
	default:
		return nil, nil, errors.New("vector options are not enabled")
	}
	bridge, err := vectorbridge.New(provider)
	if err != nil {
		return nil, nil, fmt.Errorf("create Core Vector Embedder bridge: %w", err)
	}
	index, err := sqlitevector.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open SQLite Vector Index: %w", err)
	}
	adapter, err := vectorroute.New(bridge, index, core)
	if err != nil {
		_ = index.Close()
		return nil, nil, fmt.Errorf("create Core Vector Adapter: %w", err)
	}
	return index, adapter, nil
}
