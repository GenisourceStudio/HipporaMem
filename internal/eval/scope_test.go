package eval

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
)

func TestRunScopeIsolation(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir()+"/t.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	embedder := lexvec.NewEmbedder()
	index := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, embedder, index)
	runner := NewRunner(store, retrieval, app.NewVectorIndexer(embedder, index))

	seeds := RetrievalSeedsV1()
	ds := RetrievalV1()
	scope := app.Scope{AgentID: "agent-1", ProjectID: "proj-1"}
	if _, _, err := runner.Run(ctx, seeds, ds, scope, 10); err != nil {
		t.Fatalf("run: %v", err)
	}

	// "MySQL" only appears in the proj-2 memory; searching proj-1 must be empty.
	violations, err := runner.RunScopeIsolation(ctx, ScopeIsolationV1(), scope)
	if err != nil {
		t.Fatalf("scope isolation: %v", err)
	}
	if len(violations) != 0 {
		t.Errorf("scope isolation violations = %v, want none", violations)
	}
}

func TestScopeIsolationDetectsLeak(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir()+"/t.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	embedder := lexvec.NewEmbedder()
	index := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, embedder, index)
	runner := NewRunner(store, retrieval, app.NewVectorIndexer(embedder, index))

	// Seed the proj-2 memory but query under proj-1 with a query that matches it.
	seeds := RetrievalSeedsV1()
	ds := RetrievalV1()
	scope := app.Scope{AgentID: "agent-1", ProjectID: "proj-1"}
	if _, _, err := runner.Run(ctx, seeds, ds, scope, 10); err != nil {
		t.Fatalf("run: %v", err)
	}

	// Query "MySQL" under the WRONG scope (proj-2) should find the memory —
	// confirming the isolation test is actually sensitive to scope.
	leakScope := app.Scope{AgentID: "agent-1", ProjectID: "proj-2"}
	violations, err := runner.RunScopeIsolation(ctx, []string{"MySQL"}, leakScope)
	if err != nil {
		t.Fatalf("scope isolation: %v", err)
	}
	// Under proj-2, "MySQL" matches the proj-2 memory, so it should be a
	// "violation" (non-empty result) — proving the check is scope-aware.
	if len(violations) != 1 {
		t.Errorf("expected 1 violation under proj-2 scope, got %v", violations)
	}
}
