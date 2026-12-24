package coreretrieval_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	coreapp "hippora/internal/core/application"
	core "hippora/internal/core/domain"
	consolidationports "hippora/internal/consolidation/ports"
	"hippora/internal/consolidation/adapters/coreretrieval"
)

func openStore(t *testing.T) *sqlitecore.Store {
	t.Helper()
	store, err := sqlitecore.Open(context.Background(), filepath.Join(t.TempDir(), "matcher.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func seed(t *testing.T, store *sqlitecore.Store, id, content string, scope core.Scope, status core.MemoryStatus) core.Memory {
	t.Helper()
	memory := core.Memory{
		ID: core.MemoryID(id), Type: "fact", Content: content, Scope: scope,
		Importance: 0.7, Confidence: 0.9, Status: status,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := store.CreateMemory(context.Background(), memory); err != nil { t.Fatal(err) }
	return memory
}

func TestMatcherUsesExactScopeAndActiveDirectMatchesOnly(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	scope := core.Scope{Type: core.ScopeProject, ID: "project-a"}
	other := core.Scope{Type: core.ScopeProject, ID: "project-b"}
	anchor := seed(t, store, "anchor", "HipporaMatcher SQLite storage fact", scope, core.MemoryActive)
	seed(t, store, "related", "related memory without matching query terms", scope, core.MemoryActive)
	seed(t, store, "cross-scope", "HipporaMatcher secret other project fact", other, core.MemoryActive)
	seed(t, store, "archived", "HipporaMatcher archived fact", scope, core.MemoryArchived)

	related, err := store.GetMemory(ctx, "related")
	if err != nil { t.Fatal(err) }
	if err := store.CreateRelation(ctx, core.MemoryRelation{
		ID: "anchor-related", From: anchor.ID, To: related.ID,
		Type: core.RelationRelatedTo, Weight: 1,
	}); err != nil { t.Fatal(err) }

	retrieval := coreapp.NewRetrievalService(store)
	matcher, err := coreretrieval.NewMatcher(retrieval)
	if err != nil { t.Fatal(err) }
	results, err := matcher.FindSimilar(ctx, consolidationports.MatchRequest{
		Candidate: core.MemoryCandidate{Type: "fact", Content: "HipporaMatcher SQLite storage", Confidence: 0.9, Importance: 0.8},
		Scope: scope, Limit: 5,
	})
	if err != nil { t.Fatal(err) }
	if len(results) != 1 || results[0].ID != anchor.ID {
		t.Fatalf("expected only direct active match in exact scope, got IDs: %v", ids(results))
	}
}

func TestMatcherEnforcesLimitAndCandidateValidation(t *testing.T) {
	store := openStore(t)
	matcher, err := coreretrieval.NewMatcher(coreapp.NewRetrievalService(store))
	if err != nil { t.Fatal(err) }
	scope := core.Scope{Type: core.ScopePersonal}
	candidate := core.MemoryCandidate{Type: "fact", Content: "valid query", Confidence: 0.9, Importance: 0.5}
	for _, limit := range []int{0, -1, 51} {
		_, err := matcher.FindSimilar(context.Background(), consolidationports.MatchRequest{
			Candidate: candidate, Scope: scope, Limit: limit,
		})
		if err == nil { t.Fatalf("limit %d should be rejected", limit) }
	}
	_, err = matcher.FindSimilar(context.Background(), consolidationports.MatchRequest{
		Candidate: core.MemoryCandidate{}, Scope: scope, Limit: 5,
	})
	if err == nil { t.Fatal("invalid candidate should be rejected") }
}

type fakeRetriever struct {
	input coreapp.RetrievalInput
	result coreapp.RetrievalResult
	err error
}

func (f *fakeRetriever) Search(_ context.Context, input coreapp.RetrievalInput) (coreapp.RetrievalResult, error) {
	f.input = input
	if f.err != nil { return coreapp.RetrievalResult{}, f.err }
	return f.result, nil
}

func TestMatcherPassesBoundedExactScopeRequestAndFiltersUntrustedResults(t *testing.T) {
	scope := core.Scope{Type: core.ScopeProject, ID: "project-safe"}
	other := core.Scope{Type: core.ScopeProject, ID: "project-other"}
	valid := core.Memory{ID: "valid", Scope: scope, Status: core.MemoryActive}
	duplicate := valid
	wrongScope := core.Memory{ID: "hidden", Scope: other, Status: core.MemoryActive}
	archived := core.Memory{ID: "archived", Scope: scope, Status: core.MemoryArchived}
	retriever := &fakeRetriever{result: coreapp.RetrievalResult{Items: []coreapp.RetrievalItem{
		{Memory: valid}, {Memory: duplicate}, {Memory: wrongScope}, {Memory: archived},
	}}}
	matcher, err := coreretrieval.NewMatcher(retriever)
	if err != nil { t.Fatal(err) }
	results, err := matcher.FindSimilar(context.Background(), consolidationports.MatchRequest{
		Candidate: core.MemoryCandidate{Type: "fact", Content: "candidate content", Confidence: 0.8, Importance: 0.5},
		Scope: scope, Limit: 7,
	})
	if err != nil { t.Fatal(err) }
	if len(results) != 1 || results[0].ID != valid.ID { t.Fatalf("unexpected filtered results: %v", ids(results)) }
	if len(retriever.input.VisibleScopes) != 1 || retriever.input.VisibleScopes[0] != scope {
		t.Fatalf("retrieval scope was not exact: %+v", retriever.input.VisibleScopes)
	}
	if retriever.input.TopK != 7 || retriever.input.CandidateLimit != 35 || retriever.input.IncludeArchived || !retriever.input.DisableGraphExpansion {
		t.Fatalf("retrieval request was not bounded/safe: %+v", retriever.input)
	}
}

func TestMatcherPropagatesRetrievalFailure(t *testing.T) {
	retriever := &fakeRetriever{err: errors.New("retrieval unavailable")}
	matcher, err := coreretrieval.NewMatcher(retriever)
	if err != nil { t.Fatal(err) }
	_, err = matcher.FindSimilar(context.Background(), consolidationports.MatchRequest{
		Candidate: core.MemoryCandidate{Type: "fact", Content: "candidate", Confidence: 0.8, Importance: 0.5},
		Scope: core.Scope{Type: core.ScopePersonal}, Limit: 3,
	})
	if err == nil { t.Fatal("retrieval failure should be returned") }
}

func ids(memories []core.Memory) []core.MemoryID {
	result := make([]core.MemoryID, 0, len(memories))
	for _, memory := range memories { result = append(result, memory.ID) }
	return result
}
