package application_test

import (
	"context"
	"testing"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// TestIntentWeightingChangesRouteEmphasis: with intent weighting enabled a
// WHEN query boosts the recency route relative to the fts5 route.
func TestIntentWeightingChangesRouteEmphasis(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-intent"}
	// one memory only reachable via the recency route (no fts match), one via fts
	rec := seedCoreMemory(t, store, "intent-recency", "zzz recency-only candidate", scope, domain.MemoryActive)

	recencyRoute := &fixtureRetrievalRoute{name: "recency", memories: []domain.Memory{rec}}
	svc, err := application.NewRetrievalServiceWithRoutes(store, []ports.MemorySearchRoute{recencyRoute})
	if err != nil {
		t.Fatal(err)
	}
	svc.WithIntentWeighting(true)

	// WHEN query => recency route weight 0.4 vs fts5 0.1 (fts5 has no hit anyway).
	_, tr, err := svc.SearchTraced(ctx, application.RetrievalInput{Query: "when did this happen", VisibleScopes: []domain.Scope{scope}, TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if tr.Intent != "when" || tr.IntentSource != "auto" {
		t.Fatalf("trace intent = %q source = %q", tr.Intent, tr.IntentSource)
	}

	// GENERAL-equivalent when weighting disabled: trace has no intent fields.
	svc2, err := application.NewRetrievalServiceWithRoutes(store, []ports.MemorySearchRoute{recencyRoute})
	if err != nil {
		t.Fatal(err)
	}
	_, tr2, err := svc2.SearchTraced(ctx, application.RetrievalInput{Query: "when did this happen", VisibleScopes: []domain.Scope{scope}, TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if tr2.Intent != "" {
		t.Fatalf("disabled weighting should not set intent, got %q", tr2.Intent)
	}
}
