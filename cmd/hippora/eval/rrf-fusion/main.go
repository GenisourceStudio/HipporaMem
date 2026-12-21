// Command eval-rrf-fusion compares single-route retrieval (FTS5 only, Vector
// only) with the Core RRF fusion (FTS5 + Vector) on a labeled retrieval set.
// Retro: RET-003 (RRF fusion quality evaluation).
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

type modeReport struct {
	Mode    string          `json:"mode"`
	Metrics evalpkg.Metrics `json:"metrics"`
}

type comparison struct {
	Dataset string       `json:"dataset"`
	Queries int          `json:"queries"`
	TopK    int          `json:"top_k"`
	Cutoffs []int        `json:"cutoffs"`
	Modes   []modeReport `json:"modes"`
}

func main() {
	dbPath := flag.String("db", "", "existing Core database (read-only)")
	datasetPath := flag.String("dataset", "", "labeled retrieval dataset JSONL")
	topK := flag.Int("top-k", 10, "retrieval limit")
	embedURL := flag.String("ollama-url", ollama.DefaultBaseURL, "Ollama base URL")
	model := flag.String("model", ollama.DefaultModel, "Ollama embedding model")
	out := flag.String("out", "", "optional JSON report path")
	flag.Parse()
	if *dbPath == "" || *datasetPath == "" {
		fmt.Fprintln(os.Stderr, "eval-rrf-fusion: -db and -dataset are required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	rep, err := run(ctx, *dbPath, *datasetPath, *topK, *embedURL, *model)
	if err != nil {
		fmt.Fprintln(os.Stderr, "eval-rrf-fusion:", err)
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

func run(ctx context.Context, dbPath, datasetPath string, topK int, embedURL, model string) (comparison, error) {
	f, err := os.Open(datasetPath)
	if err != nil {
		return comparison{}, err
	}
	dataset, err := evalpkg.LoadJSONL(f)
	_ = f.Close()
	if err != nil {
		return comparison{}, err
	}
	core, err := sqlitecore.OpenReadOnly(ctx, dbPath)
	if err != nil {
		return comparison{}, err
	}
	defer core.Close()
	index, err := sqlitevector.OpenReadOnly(ctx, dbPath)
	if err != nil {
		return comparison{}, err
	}
	defer index.Close()
	embedder := ollama.NewEmbedder(ollama.Options{BaseURL: embedURL, Model: model, Timeout: 2 * time.Minute})
	if err := embedder.Initialize(ctx); err != nil {
		return comparison{}, fmt.Errorf("initialize ollama embedder: %w", err)
	}
	bridge, err := vectorbridge.New(embedder)
	if err != nil {
		return comparison{}, err
	}
	vecRoute, err := vectorroute.New(bridge, index, core)
	if err != nil {
		return comparison{}, err
	}
	ftsOnly := coreapp.NewRetrievalService(core)
	fused, err := coreapp.NewRetrievalServiceWithRoutes(core, []ports.MemorySearchRoute{vecRoute})
	if err != nil {
		return comparison{}, err
	}
	scope := domain.Scope{Type: domain.ScopeProject, ID: "hipporamem"}
	cutoffs := []int{1, 5, 10}
	runCore := func(svc *coreapp.RetrievalService, c evalpkg.Case) ([]string, error) {
		res, err := svc.Search(ctx, coreapp.RetrievalInput{Query: c.Query, VisibleScopes: []domain.Scope{scope}, TopK: topK})
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(res.Items))
		for _, it := range res.Items {
			ids = append(ids, string(it.Memory.ID))
		}
		return ids, nil
	}
	runVector := func(c evalpkg.Case) ([]string, error) {
		mems, err := vecRoute.Search(ctx, domain.MemorySearchRequest{Query: c.Query, VisibleScopes: []domain.Scope{scope}, Limit: topK})
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(mems))
		for _, m := range mems {
			ids = append(ids, string(m.ID))
		}
		return ids, nil
	}
	kinds := []struct {
		name string
		run  func(evalpkg.Case) ([]string, error)
	}{
		{"fts5_only", func(c evalpkg.Case) ([]string, error) { return runCore(ftsOnly, c) }},
		{"vector_only", runVector},
		{"rrf_fused", func(c evalpkg.Case) ([]string, error) { return runCore(fused, c) }},
	}
	rep := comparison{Dataset: datasetPath, Queries: len(dataset.Cases), TopK: topK, Cutoffs: cutoffs}
	for _, k := range kinds {
		preds := make([]evalpkg.Prediction, 0, len(dataset.Cases))
		for _, c := range dataset.Cases {
			ids, err := k.run(c)
			if err != nil {
				return comparison{}, fmt.Errorf("%s: %w", k.name, err)
			}
			preds = append(preds, evalpkg.Prediction{CaseID: c.ID, RankedMemoryIDs: ids})
		}
		metrics, err := evalpkg.Evaluate(dataset, preds, cutoffs)
		if err != nil {
			return comparison{}, err
		}
		rep.Modes = append(rep.Modes, modeReport{Mode: k.name, Metrics: metrics})
	}
	return rep, nil
}
