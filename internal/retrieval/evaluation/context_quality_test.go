package evaluation

import (
	"context"
	"testing"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func contextFixtureResults() []application.RetrievalResult {
	memA := domain.Memory{ID: "mem-a", Content: "alpha content", SourceRef: "agent://s#1"}
	memB := domain.Memory{ID: "mem-b", Content: "beta content", SourceRef: "agent://s#2"}
	memC := domain.Memory{ID: "mem-c", Content: "gamma content"}
	return []application.RetrievalResult{
		{
			Items:   []application.RetrievalItem{{Memory: memA}, {Memory: memB}},
			Context: application.ContextBundle{Text: "x", MemoryIDs: []domain.MemoryID{"mem-a", "mem-b"}, EstimatedTokens: 5, TokenBudget: 100, Truncated: false},
		},
		{
			Items:   []application.RetrievalItem{{Memory: memC}},
			Context: application.ContextBundle{Text: "y", MemoryIDs: []domain.MemoryID{"mem-c"}, EstimatedTokens: 2, TokenBudget: 100, Truncated: false},
		},
	}
}

func TestContextQualityMetricsHappyPath(t *testing.T) {
	searcher := &recordingSearcher{results: contextFixtureResults()}
	m, err := EvaluateContextQuality(context.Background(), searcher, fixtureDataset(), ContextQualityConfig{
		VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}, TopK: 10, TokenBudget: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !m.BudgetHonored || m.BudgetViolations != 0 {
		t.Fatalf("budget: %+v", m)
	}
	if m.DuplicateQueries != 0 || m.DuplicateIDs != 0 {
		t.Fatalf("dupes: %+v", m)
	}
	if m.Queries != 2 || m.ContextRecallAtK != 1 || m.ContextMRR < 0.99 || m.HitRate != 1 {
		t.Fatalf("relevance: %+v", m)
	}
	if m.ProvenanceMissing != 1 {
		t.Fatalf("want one missing provenance (mem-c), got %+v", m)
	}
}

func TestContextQualityFlagsBudgetViolationAndDuplicatesAndBadTruncation(t *testing.T) {
	bad := []application.RetrievalResult{
		// EstimatedTokens > budget => violation; duplicate memory ID; truncated false but should be true
		{
			Items:   []application.RetrievalItem{{Memory: domain.Memory{ID: "mem-a", Content: "c", SourceRef: "s"}}, {Memory: domain.Memory{ID: "mem-x", Content: "c2", SourceRef: "s"}}},
			Context: application.ContextBundle{MemoryIDs: []domain.MemoryID{"mem-a", "mem-a"}, EstimatedTokens: 500, TokenBudget: 100, Truncated: false},
		},
		{
			Items:   []application.RetrievalItem{{Memory: domain.Memory{ID: "mem-c", Content: "c3", SourceRef: "s"}}},
			Context: application.ContextBundle{MemoryIDs: []domain.MemoryID{"mem-c"}, EstimatedTokens: 1, TokenBudget: 100, Truncated: false},
		},
	}
	searcher := &recordingSearcher{results: bad}
	m, err := EvaluateContextQuality(context.Background(), searcher, fixtureDataset(), ContextQualityConfig{
		VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}, TopK: 10, TokenBudget: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.BudgetHonored || m.BudgetViolations != 1 {
		t.Fatalf("budget: %+v", m)
	}
	if m.DuplicateQueries != 1 || m.DuplicateIDs != 1 {
		t.Fatalf("dupes: %+v", m)
	}
	if m.TruncationCorrect != 1 {
		t.Fatalf("truncation correctness: %+v", m)
	}
	if m.TruncationReported != 0 {
		t.Fatalf("truncation reported: %+v", m)
	}
}

func TestContextQualityRequiresSearcherAndScopes(t *testing.T) {
	if _, err := EvaluateContextQuality(context.Background(), nil, fixtureDataset(), ContextQualityConfig{VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}}); err == nil {
		t.Fatal("nil searcher must fail")
	}
	if _, err := EvaluateContextQuality(context.Background(), &recordingSearcher{}, fixtureDataset(), ContextQualityConfig{}); err == nil {
		t.Fatal("empty scopes must fail")
	}
}
