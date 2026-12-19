package evaluation

import (
	"context"
	"errors"
	"fmt"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// Searcher is the read-only application boundary used by the benchmark runner.
// RetrievalService satisfies this interface without an adapter.
type Searcher interface {
	Search(context.Context, application.RetrievalInput) (application.RetrievalResult, error)
}

type RunnerConfig struct {
	VisibleScopes []domain.Scope `json:"visible_scopes"`
	TopK int `json:"top_k"`
	CandidateLimit int `json:"candidate_limit"`
	RRFConstant int `json:"rrf_constant"`
	MaxGraphDepth int `json:"max_graph_depth"`
	MaxNeighborsPerNode int `json:"max_neighbors_per_node"`
	TokenBudget int `json:"token_budget"`
	IncludeArchived bool `json:"include_archived"`
	DisableGraphExpansion bool `json:"disable_graph_expansion"`
}

type QueryTrace struct {
	CaseID string `json:"case_id"`
	RankedMemoryIDs []string `json:"ranked_memory_ids"`
	RouteHits map[string]int `json:"route_hits"`
	GraphExpansionHits int `json:"graph_expansion_hits"`
}

type RunResult struct {
	Report Report `json:"report"`
	Config RunnerConfig `json:"config"`
	Predictions []Prediction `json:"predictions"`
	Traces []QueryTrace `json:"traces"`
}

// NormalizeRunnerConfig fills in evaluation defaults and records them in the
// report so runs can be compared reproducibly. The evaluation default TopK is
// 10 (aligned with common open-source memory benchmarks such as Mem0's LoCoMo
// runner), independent of the RetrievalService's own implicit default.
func NormalizeRunnerConfig(config RunnerConfig) (RunnerConfig, error) {
	if len(config.VisibleScopes) == 0 { return RunnerConfig{}, errors.New("at least one visible scope is required") }
	for _, scope := range config.VisibleScopes {
		if err := scope.Validate(); err != nil { return RunnerConfig{}, fmt.Errorf("invalid visible scope: %w", err) }
	}
	if config.TopK <= 0 { config.TopK = 10 }
	if config.TopK > 100 { config.TopK = 100 }
	if config.CandidateLimit <= 0 { config.CandidateLimit = config.TopK * 5 }
	if config.CandidateLimit < config.TopK { config.CandidateLimit = config.TopK }
	if config.CandidateLimit > 1000 { config.CandidateLimit = 1000 }
	if config.RRFConstant <= 0 { config.RRFConstant = 60 }
	if config.RRFConstant > 10000 { return RunnerConfig{}, errors.New("RRF constant must not exceed 10000") }
	if config.MaxGraphDepth <= 0 { config.MaxGraphDepth = 1 }
	if config.MaxGraphDepth > 2 { return RunnerConfig{}, errors.New("maximum graph depth is 2") }
	if config.MaxNeighborsPerNode <= 0 { config.MaxNeighborsPerNode = 5 }
	if config.MaxNeighborsPerNode > 50 { config.MaxNeighborsPerNode = 50 }
	if config.TokenBudget < 0 { return RunnerConfig{}, errors.New("token budget cannot be negative") }
	config.VisibleScopes = append([]domain.Scope(nil), config.VisibleScopes...)
	return config, nil
}

// Run executes each benchmark query through the supplied Core Retrieval
// service. It only calls Search; it never creates, updates, archives, or
// deletes memories or relations.
func Run(ctx context.Context, searcher Searcher, dataset Dataset, kind DatasetKind, config RunnerConfig, cutoffs []int) (RunResult, error) {
	if searcher == nil { return RunResult{}, errors.New("retrieval searcher is required") }
	if err := validateDataset(dataset); err != nil { return RunResult{}, err }
	if err := validateManifestKind(kind); err != nil { return RunResult{}, err }
	if len(cutoffs) == 0 { return RunResult{}, errors.New("at least one metric cutoff is required") }
	seenCutoffs := map[int]bool{}
	for _, k := range cutoffs {
		if k < 1 || k > 1000 { return RunResult{}, fmt.Errorf("cutoff %d must be within [1,1000]", k) }
		if seenCutoffs[k] { return RunResult{}, fmt.Errorf("duplicate cutoff %d", k) }
		seenCutoffs[k] = true
	}
	if err := ctx.Err(); err != nil { return RunResult{}, err }
	normalized, err := NormalizeRunnerConfig(config)
	if err != nil { return RunResult{}, err }

	predictions := make([]Prediction, 0, len(dataset.Cases))
	traces := make([]QueryTrace, 0, len(dataset.Cases))
	for _, benchmarkCase := range dataset.Cases {
		if err := ctx.Err(); err != nil { return RunResult{}, err }
		result, err := searcher.Search(ctx, application.RetrievalInput{
			Query: benchmarkCase.Query,
			VisibleScopes: normalized.VisibleScopes,
			IncludeArchived: normalized.IncludeArchived,
			DisableGraphExpansion: normalized.DisableGraphExpansion,
			TopK: normalized.TopK,
			CandidateLimit: normalized.CandidateLimit,
			RRFConstant: normalized.RRFConstant,
			MaxGraphDepth: normalized.MaxGraphDepth,
			MaxNeighborsPerNode: normalized.MaxNeighborsPerNode,
			TokenBudget: normalized.TokenBudget,
		})
		if err != nil { return RunResult{}, fmt.Errorf("run retrieval for case %q: %w", benchmarkCase.ID, err) }
		prediction := Prediction{CaseID: benchmarkCase.ID, RankedMemoryIDs: make([]string, 0, len(result.Items))}
		trace := QueryTrace{CaseID: benchmarkCase.ID, RankedMemoryIDs: make([]string, 0, len(result.Items)), RouteHits: map[string]int{}}
		for _, item := range result.Items {
			id := string(item.Memory.ID)
			prediction.RankedMemoryIDs = append(prediction.RankedMemoryIDs, id)
			trace.RankedMemoryIDs = append(trace.RankedMemoryIDs, id)
			for _, route := range item.MatchedRoutes { trace.RouteHits[route]++ }
			if item.Depth > 0 { trace.GraphExpansionHits++ }
		}
		predictions = append(predictions, prediction)
		traces = append(traces, trace)
	}
	report, err := BuildReport(dataset, predictions, kind, cutoffs)
	if err != nil { return RunResult{}, err }
	return RunResult{Report: report, Config: normalized, Predictions: predictions, Traces: traces}, nil
}
