package evaluation

import (
	"context"
	"fmt"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// ContextQualityConfig is the retrieval input used for a context-assembly
// evaluation run (RET-007): the same labeled Dataset is sent through the
// Core Retrieval Service and its returned ContextBundle is measured.
type ContextQualityConfig struct {
	VisibleScopes  []domain.Scope `json:"visible_scopes"`
	TopK           int            `json:"top_k"`
	CandidateLimit int            `json:"candidate_limit"`
	TokenBudget    int            `json:"token_budget"`
}

// ContextQualityMetrics summarizes whether the ContextBundle honours the
// assembly contract: token budget, de-duplication, provenance, truncation
// flag, and relevance of the emitted context.
type ContextQualityMetrics struct {
	Queries int `json:"queries"`

	// Token budget: every query's estimated tokens must stay within the budget.
	BudgetHonored    bool    `json:"budget_honored"`
	MaxTokensUsed    int     `json:"max_tokens_used"`
	AvgTokensUsed    float64 `json:"avg_tokens_used"`
	BudgetViolations int     `json:"budget_violations"`

	// De-duplication: the ContextBundle.MemoryIDs must not repeat a memory.
	DuplicateQueries int `json:"duplicate_queries"`
	DuplicateIDs     int `json:"duplicate_ids"`
	DuplicateContent int `json:"duplicate_content_queries"`

	// Provenance: every emitted memory should carry source references.
	ProvenanceMissing  int     `json:"provenance_missing"`
	ProvenanceCoverage float64 `json:"provenance_coverage"`

	// Truncation: Truncated must be true when at least one bundled item was
	// dropped by the budget and false otherwise.
	TruncationReported int `json:"truncation_reported"`
	TruncationCorrect  int `json:"truncation_correct"`

	// Relevance: recall of the gold evidence by the context bundle IDs.
	ContextRecallAtK float64 `json:"context_recall_at_k"`
	ContextMRR       float64 `json:"context_mrr"`
	HitRate          float64 `json:"context_hit_rate"`
}

// EvaluateContextQuality runs the dataset through the searcher and measures
// the returned ContextBundle. It is read-only and does not change retrieval.
func EvaluateContextQuality(ctx context.Context, searcher Searcher, dataset Dataset, config ContextQualityConfig) (ContextQualityMetrics, error) {
	if searcher == nil {
		return ContextQualityMetrics{}, fmt.Errorf("searcher is required")
	}
	if err := validateDataset(dataset); err != nil {
		return ContextQualityMetrics{}, err
	}
	if len(config.VisibleScopes) == 0 {
		return ContextQualityMetrics{}, fmt.Errorf("at least one visible scope is required")
	}
	if config.TopK <= 0 {
		config.TopK = 10
	}
	metrics := ContextQualityMetrics{BudgetHonored: true, Queries: len(dataset.Cases)}
	var totalTokens float64
	var totalRecall float64
	var totalMRR float64
	var hits int

	for _, c := range dataset.Cases {
		res, err := searcher.Search(ctx, application.RetrievalInput{
			Query: c.Query, VisibleScopes: config.VisibleScopes,
			TopK: config.TopK, CandidateLimit: config.CandidateLimit, TokenBudget: config.TokenBudget,
		})
		if err != nil {
			return ContextQualityMetrics{}, fmt.Errorf("context quality search %q: %w", c.ID, err)
		}

		ctxIDs := make([]string, 0, len(res.Context.MemoryIDs))
		seen := make(map[domain.MemoryID]bool, len(res.Context.MemoryIDs))
		dup := 0
		for _, id := range res.Context.MemoryIDs {
			if seen[id] {
				dup++
				continue
			}
			seen[id] = true
			ctxIDs = append(ctxIDs, string(id))
		}
		if dup > 0 {
			metrics.DuplicateQueries++
			metrics.DuplicateIDs += dup
		}

		// duplicate content among the emitted context entries
		contentSeen := map[string]bool{}
		for _, item := range res.Items {
			if !seen[item.Memory.ID] {
				continue
			}
			if contentSeen[item.Memory.Content] {
				metrics.DuplicateContent++
				break
			}
			contentSeen[item.Memory.Content] = true
		}

		// provenance coverage
		sourceful := 0
		for _, item := range res.Items {
			if !seen[item.Memory.ID] {
				continue
			}
			if len(item.Memory.CanonicalSourceRefs()) > 0 {
				sourceful++
			} else {
				metrics.ProvenanceMissing++
			}
		}
		if len(seen) > 0 {
			metrics.ProvenanceCoverage += float64(sourceful) / float64(len(seen))
		}

		if config.TokenBudget > 0 {
			if res.Context.EstimatedTokens > config.TokenBudget {
				metrics.BudgetViolations++
				metrics.BudgetHonored = false
			}
		}
		totalTokens += float64(res.Context.EstimatedTokens)
		if res.Context.EstimatedTokens > metrics.MaxTokensUsed {
			metrics.MaxTokensUsed = res.Context.EstimatedTokens
		}
		if res.Context.Truncated {
			metrics.TruncationReported++
		}
		// Truncated must be true iff some retrieved item is missing from the bundle.
		itemIDs := make(map[domain.MemoryID]bool, len(res.Items))
		for _, item := range res.Items {
			itemIDs[item.Memory.ID] = true
		}
		expectedTrunc := false
		for id := range itemIDs {
			if !seen[id] {
				expectedTrunc = true
				break
			}
		}
		if res.Context.Truncated == expectedTrunc {
			metrics.TruncationCorrect++
		}

		// relevance of the context bundle
		gold := map[string]bool{}
		for _, id := range c.RelevantMemoryIDs {
			gold[id] = true
		}
		found := 0
		for i, id := range ctxIDs {
			if gold[id] {
				found++
				if i+1 < 1 {
					_ = i
				}
			}
		}
		// MRR over context order
		mrr := 0.0
		for i, id := range ctxIDs {
			if gold[id] {
				mrr = 1.0 / float64(i+1)
				break
			}
		}
		if found > 0 {
			hits++
		}
		if len(gold) > 0 {
			totalRecall += float64(found) / float64(len(gold))
		}
		totalMRR += mrr
	}
	if metrics.Queries > 0 {
		metrics.AvgTokensUsed = totalTokens / float64(metrics.Queries)
		metrics.ProvenanceCoverage /= float64(metrics.Queries)
		metrics.ContextRecallAtK = totalRecall / float64(metrics.Queries)
		metrics.ContextMRR = totalMRR / float64(metrics.Queries)
		metrics.HitRate = float64(hits) / float64(metrics.Queries)
	}
	return metrics, nil
}
