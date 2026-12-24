package application_test

import (
	"context"
	"strings"
	"testing"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func TestSearchTracedRecordsRoutesFusionAndSelectionWithoutContent(t *testing.T) {
	store := openRetrievalStore(t)
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-trace"}
	seedCoreMemory(t, store, "trace-one", "tracetoken one content", scope, domain.MemoryActive)
	seedCoreMemory(t, store, "trace-two", "tracetoken two content", scope, domain.MemoryActive)

	svc := application.NewRetrievalService(store)
	res, trace, err := svc.SearchTraced(context.Background(), application.RetrievalInput{
		Query: "tracetoken", VisibleScopes: []domain.Scope{scope}, TopK: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || len(trace.SelectedIDs) != 2 {
		t.Fatalf("selected = %v, want 2", trace.SelectedIDs)
	}
	if len(trace.RouteNames) == 0 || trace.RouteNames[0] != "fts5" {
		t.Fatalf("route names = %v", trace.RouteNames)
	}
	if trace.RouteCandidates["fts5"] != 2 || trace.RouteAccepted["fts5"] != 2 {
		t.Fatalf("route counts = %v accepted=%v", trace.RouteCandidates, trace.RouteAccepted)
	}
	if trace.FusedCount != 2 || len(trace.FusedIDs) != 2 {
		t.Fatalf("fused = %d %v", trace.FusedCount, trace.FusedIDs)
	}
	if trace.QueryHash == "" || strings.Contains(trace.QueryHash, "tracetoken") {
		t.Fatalf("query hash should not contain query text: %q", trace.QueryHash)
	}
	// Trace must not carry content or the raw query.
	joined := strings.Join([]string{trace.QueryHash, strings.Join(trace.SelectedIDs, ",")}, "|")
	if strings.Contains(joined, "tracetoken") {
		t.Fatal("trace leaked raw query text")
	}
}

func TestSearchTracedRecordsFilterReasonsForInvisibleScope(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	visible := domain.Scope{Type: domain.ScopeProject, ID: "project-visible"}
	hidden := domain.Scope{Type: domain.ScopeProject, ID: "project-hidden"}
	seedCoreMemory(t, store, "trace-visible", "tracefilter visible content", visible, domain.MemoryActive)
	hiddenMemory := seedCoreMemory(t, store, "trace-hidden", "tracefilter hidden content", hidden, domain.MemoryActive)
	route := &fixtureRetrievalRoute{name: "leaky", memories: []domain.Memory{hiddenMemory}}
	svc, err := application.NewRetrievalServiceWithRoutes(store, []ports.MemorySearchRoute{route})
	if err != nil {
		t.Fatal(err)
	}
	_, trace, err := svc.SearchTraced(ctx, application.RetrievalInput{Query: "tracefilter", VisibleScopes: []domain.Scope{visible}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if trace.Filtered < 1 || trace.FilterReasons["scope"] < 1 {
		t.Fatalf("want scope filter reason, got %+v", trace.FilterReasons)
	}
	for _, id := range trace.SelectedIDs {
		if id == "trace-hidden" {
			t.Fatal("hidden scope memory selected")
		}
	}
}

func TestSearchTracedMatchesSearchResultAndRecordsRerank(t *testing.T) {
	store := openRetrievalStore(t)
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-trace-rerank"}
	seedCoreMemory(t, store, "trace-rerank-a", "tracererank alpha", scope, domain.MemoryActive)
	seedCoreMemory(t, store, "trace-rerank-b", "tracererank beta", scope, domain.MemoryActive)
	svc := application.NewRetrievalService(store)
	plain, err := svc.Search(context.Background(), application.RetrievalInput{Query: "tracererank", VisibleScopes: []domain.Scope{scope}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	traced, trace, err := svc.SearchTraced(context.Background(), application.RetrievalInput{Query: "tracererank", VisibleScopes: []domain.Scope{scope}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Items) != len(traced.Items) {
		t.Fatalf("traced and plain differ: %d vs %d", len(plain.Items), len(traced.Items))
	}
	if trace.Reranked {
		t.Fatal("no reranker configured; Reranked must be false")
	}
}

func TestSearchTracedRecordsRerankInputOutputAndChanged(t *testing.T) {
	store := openRetrievalStore(t)
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-trace-rerank-change"}
	first := seedCoreMemory(t, store, "trace-rr-first", "tracerankmarker first content", scope, domain.MemoryActive)
	second := seedCoreMemory(t, store, "trace-rr-second", "tracerankmarker second content", scope, domain.MemoryActive)
	// A reranker that deterministically reverses whatever the input order was,
	// so the assertion does not depend on UpdatedAt tie-breaking.
	reranker := &reversingReranker{}
	svc, err := application.NewRetrievalServiceWithRoutesAndReranker(store, nil, reranker)
	if err != nil {
		t.Fatal(err)
	}
	_, trace, err := svc.SearchTraced(context.Background(), application.RetrievalInput{Query: "tracerankmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	_ = first
	_ = second
	if !trace.Reranked || len(trace.RerankInputIDs) == 0 || len(trace.RerankOutputIDs) == 0 {
		t.Fatalf("rerank trace missing: %+v", trace)
	}
	if trace.RerankChanged == 0 {
		t.Fatalf("rerank reordered candidates but changed=0: %+v", trace)
	}
	if trace.SelectedIDs[0] == trace.RerankInputIDs[0] {
		t.Fatalf("reversing reranker was not applied: %v", trace.SelectedIDs)
	}
	if trace.SelectedIDs[0] != trace.RerankOutputIDs[0] {
		t.Fatalf("selected first = %q, want reranked first %q", trace.SelectedIDs[0], trace.RerankOutputIDs[0])
	}
}

type reversingReranker struct{}

func (r *reversingReranker) Rerank(_ context.Context, _ string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	out := make([]domain.MemoryID, 0, len(candidates))
	for i := len(candidates) - 1; i >= 0; i-- {
		out = append(out, candidates[i].ID)
	}
	return out, nil
}
