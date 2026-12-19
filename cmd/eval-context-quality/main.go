// Command eval-context-quality measures the Core ContextBundle contract
// (RET-007) on a labeled dataset: token budget, de-duplication, provenance,
// truncation and context relevance. It runs the real Core RetrievalService
// (FTS5 + optional Ollama Vector Route) read-only against the existing Core db.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	evalpkg "hippora/internal/retrieval/evaluation"
)

type report struct {
	Dataset string                        `json:"dataset"`
	Vector  bool                          `json:"vector"`
	Config  evalpkg.ContextQualityConfig  `json:"config"`
	Metrics evalpkg.ContextQualityMetrics `json:"metrics"`
}

func main() {
	dbPath := flag.String("db", "", "existing Core database (read-only)")
	datasetPath := flag.String("dataset", "", "labeled retrieval dataset JSONL")
	vector := flag.Bool("vector", false, "also enable the Ollama Vector Route (FTS5 + Vector RRF)")
	embedURL := flag.String("ollama-url", ollama.DefaultBaseURL, "Ollama base URL")
	model := flag.String("model", ollama.DefaultModel, "Ollama embedding model")
	topK := flag.Int("top-k", 10, "retrieval TopK")
	budget := flag.Int("token-budget", 0, "token budget (0 = unbounded)")
	out := flag.String("out", "", "optional JSON report path")
	flag.Parse()
	if *dbPath == "" || *datasetPath == "" {
		fmt.Fprintln(os.Stderr, "eval-context-quality: -db and -dataset are required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	rep, err := run(ctx, *dbPath, *datasetPath, *vector, *embedURL, *model, *topK, *budget)
	if err != nil {
		fmt.Fprintln(os.Stderr, "eval-context-quality:", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	if *out == "" {
		fmt.Println(string(b))
		return
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "wrote", *out)
}

func run(ctx context.Context, dbPath, datasetPath string, vector bool, embedURL, model string, topK, budget int) (report, error) {
	f, err := os.Open(datasetPath)
	if err != nil {
		return report{}, err
	}
	dataset, err := evalpkg.LoadJSONL(f)
	_ = f.Close()
	if err != nil {
		return report{}, err
	}
	core, err := sqlitecore.OpenReadOnly(ctx, dbPath)
	if err != nil {
		return report{}, err
	}
	defer core.Close()
	var routes []ports.MemorySearchRoute
	if vector {
		index, err := sqlitevector.OpenReadOnly(ctx, dbPath)
		if err != nil {
			return report{}, err
		}
		defer index.Close()
		embedder := ollama.NewEmbedder(ollama.Options{BaseURL: embedURL, Model: model, Timeout: 2 * time.Minute})
		if err := embedder.Initialize(ctx); err != nil {
			return report{}, fmt.Errorf("initialize ollama embedder: %w", err)
		}
		bridge, err := vectorbridge.New(embedder)
		if err != nil {
			return report{}, err
		}
		vr, err := vectorroute.New(bridge, index, core)
		if err != nil {
			return report{}, err
		}
		routes = append(routes, vr)
	}
	svc, err := coreapp.NewRetrievalServiceWithRoutes(core, routes)
	if err != nil {
		return report{}, err
	}
	scope := domain.Scope{Type: domain.ScopeProject, ID: "hipporamem"}
	cfg := evalpkg.ContextQualityConfig{VisibleScopes: []domain.Scope{scope}, TopK: topK, TokenBudget: budget}
	m, err := evalpkg.EvaluateContextQuality(ctx, svc, dataset, cfg)
	if err != nil {
		return report{}, err
	}
	return report{Dataset: datasetPath, Vector: vector, Config: cfg, Metrics: m}, nil
}
