package eval

import (
	"context"
	"fmt"
	"io"

	"hippora/internal/app"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

// Runner executes a retrieval evaluation against a live RetrievalService and
// a fixed dataset, producing repeatable metrics (docs 09 §15, §17).
type Runner struct {
	store     storage.Store
	retrieval *app.RetrievalService
	indexer   *app.VectorIndexer
}

// NewRunner builds a Runner. The indexer is optional; when set, seeds are also
// indexed so the vector route participates in evaluation.
func NewRunner(store storage.Store, retrieval *app.RetrievalService, indexer *app.VectorIndexer) *Runner {
	return &Runner{store: store, retrieval: retrieval, indexer: indexer}
}

// Seed writes a set of (id, content, scope) memories into the store so the
// retrieval queries have something to retrieve. It is idempotent per unique id.
type SeedMemory struct {
	ID              domain.ID
	Content         string
	CognitiveType   domain.CognitiveType
	ContentCategory domain.ContentCategory
	AgentID         string
	ProjectID       string
	Metadata        map[string]any
}

// Seed writes the given memories into the store (idempotent per unique id) and
// indexes them when an indexer is configured. It is exposed for callers that
// seed without running a retrieval dataset (e.g. the LoCoMo QA runner).
func (r *Runner) Seed(ctx context.Context, seeds []SeedMemory) error {
	for _, sm := range seeds {
		m := &domain.Memory{
			ID:                sm.ID,
			AgentID:           sm.AgentID,
			ProjectID:         sm.ProjectID,
			CognitiveType:     sm.CognitiveType,
			ContentCategory:   sm.ContentCategory,
			Content:           sm.Content,
			NormalizedContent: sm.Content,
			Confidence:        0.9,
			Importance:        0.8,
			Status:            domain.StatusActive,
			CurrentVersion:    1,
			Metadata:          sm.Metadata,
		}
		if err := r.store.Memories().Create(ctx, m); err != nil {
			return fmt.Errorf("seed memory %s: %w", sm.ID, err)
		}
		if r.indexer != nil {
			_ = r.indexer.IndexMemory(ctx, m)
		}
	}
	return nil
}

// Run seeds memories, runs each dataset query, and returns per-query ranked
// results plus aggregated metrics.
func (r *Runner) Run(ctx context.Context, seeds []SeedMemory, ds Dataset, scope app.Scope, k int) (*Metrics, map[string][]RankedResult, error) {
	if err := r.Seed(ctx, seeds); err != nil {
		return nil, nil, err
	}

	results := make(map[string][]RankedResult)
	for _, q := range ds.Queries {
		relevantSet := map[string]bool{}
		for _, id := range q.Relevant {
			relevantSet[id] = true
		}

		out, err := r.retrieval.Search(ctx, app.SearchInput{
			Query: q.Query,
			Scope: scope,
			TopK:  k,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("query %q: %w", q.Query, err)
		}

		var ranked []RankedResult
		for _, item := range out.Bundle.Items {
			ranked = append(ranked, RankedResult{
				MemoryID: item.MemoryID,
				Relevant: relevantSet[item.MemoryID],
			})
		}
		results[q.Query] = ranked
	}

	metrics := ComputeMetrics(results, k)
	return &metrics, results, nil
}

// RunScopeIsolation verifies that each query returns ZERO results under the
// given scope (docs 09 §11, docs 08 §12). It returns a list of violated
// queries (empty means all passed).
func (r *Runner) RunScopeIsolation(ctx context.Context, queries []string, scope app.Scope) ([]string, error) {
	var violations []string
	for _, q := range queries {
		out, err := r.retrieval.Search(ctx, app.SearchInput{Query: q, Scope: scope, TopK: 20})
		if err != nil {
			return nil, fmt.Errorf("scope isolation query %q: %w", q, err)
		}
		if len(out.Bundle.Items) > 0 {
			violations = append(violations, q)
		}
	}
	return violations, nil
}

// Report writes a human-readable evaluation report to w.
func Report(w io.Writer, ds Dataset, metrics *Metrics, k int, results map[string][]RankedResult) {
	fmt.Fprintf(w, "Dataset: %s (v%s)\n", ds.Name, ds.Version)
	fmt.Fprintf(w, "Queries: %d\n", metrics.Queries)
	fmt.Fprintf(w, "--- Retrieval metrics (K=%d) ---\n", k)
	fmt.Fprintf(w, "Precision@%d: %.4f\n", k, metrics.PrecisionAtK)
	fmt.Fprintf(w, "Recall@%d:    %.4f\n", k, metrics.RecallAtK)
	fmt.Fprintf(w, "MRR:          %.4f\n", metrics.MRR)
	fmt.Fprintf(w, "nDCG@%d:      %.4f\n", k, metrics.NDCG)
	fmt.Fprintf(w, "--- Per-query ---\n")
	for _, q := range ds.Queries {
		ranked := results[q.Query]
		fmt.Fprintf(w, "  query=%q -> %d results\n", q.Query, len(ranked))
	}
}
