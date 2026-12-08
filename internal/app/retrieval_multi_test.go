package app

import (
	"context"
	"sync/atomic"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

// countingEmbedder records how many times Embed is invoked.
type countingEmbedder struct {
	inner storage.Embedder
	calls *int64
}

func (c *countingEmbedder) Embed(ctx context.Context, text string) (storage.Vector, error) {
	atomic.AddInt64(c.calls, 1)
	return c.inner.Embed(ctx, text)
}
func (c *countingEmbedder) ID() string { return c.inner.ID() }

func seedScope(t *testing.T, store *sqlite.Store, indexer *VectorIndexer, id, agentID, projectID, content string) {
	t.Helper()
	m := &domain.Memory{
		ID: domain.ID(id), AgentID: agentID, ProjectID: projectID,
		CognitiveType: "episodic", ContentCategory: "conversation_turn",
		Content: content, NormalizedContent: content,
		Status: domain.StatusActive, Confidence: 0.9, Importance: 0.8, CurrentVersion: 1,
	}
	ctx := context.Background()
	if err := store.Memories().Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := indexer.IndexMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
}

// TestSearchMultiEmbedsOnce verifies that searching several scopes for the same
// query costs a single embedding call (docs 18 §10.5).
func TestSearchMultiEmbedsOnce(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	var calls int64
	emb := &countingEmbedder{inner: lexvec.NewEmbedder(), calls: &calls}
	idx := lexvec.NewIndex()
	retrieval := NewRetrievalService(store, emb, idx)
	indexer := NewVectorIndexer(emb, idx)

	seedScope(t, store, indexer, "m-a", "a1", "p", "I love painting sunrises")
	seedScope(t, store, indexer, "m-b", "b1", "p", "I prefer hiking in the mountains")
	atomic.StoreInt64(&calls, 0)

	scopes := []Scope{{AgentID: "a1", ProjectID: "p"}, {AgentID: "b1", ProjectID: "p"}}
	out, err := retrieval.SearchMulti(ctx, "painting sunrises", scopes, 10)
	if err != nil {
		t.Fatal(err)
	}

	if got := atomic.LoadInt64(&calls); got != 1 {
		t.Errorf("embed calls = %d, want 1 (one embedding reused across scopes)", got)
	}
	if len(out.Bundle.Items) == 0 {
		t.Fatal("no results")
	}

	// Both scopes must contribute.
	agents := map[string]bool{}
	for _, it := range out.Bundle.Items {
		agents[it.MemoryID] = true
	}
	if !agents["m-a"] || !agents["m-b"] {
		t.Errorf("merged results missing a scope: %v", agents)
	}
}

// TestSearchMultiMatchesPerScopeSearch ensures SearchMulti returns the same
// memories as running Search once per scope.
func TestSearchMultiMatchesPerScopeSearch(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	retrieval := NewRetrievalService(store, emb, idx)
	indexer := NewVectorIndexer(emb, idx)

	seedScope(t, store, indexer, "m-a1", "a1", "p", "sunrise painting at the lake")
	seedScope(t, store, indexer, "m-a2", "a1", "p", "my cat is orange")
	seedScope(t, store, indexer, "m-b1", "b1", "p", "sunrise photography with friends")

	scopes := []Scope{{AgentID: "a1", ProjectID: "p"}, {AgentID: "b1", ProjectID: "p"}}
	const query, k = "sunrise", 5

	want := map[string]bool{}
	for _, sc := range scopes {
		out, err := retrieval.Search(ctx, SearchInput{Query: query, Scope: sc, TopK: k})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range out.Bundle.Items {
			want[it.MemoryID] = true
		}
	}

	merged, err := retrieval.SearchMulti(ctx, query, scopes, k)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, it := range merged.Bundle.Items {
		got[it.MemoryID] = true
	}

	if len(got) != len(want) {
		t.Errorf("result count = %d, want %d", len(got), len(want))
	}
	for id := range want {
		if !got[id] {
			t.Errorf("missing %q in merged result", id)
		}
	}
}

// TestSearchMultiEmptyScopes returns an empty bundle rather than erroring.
func TestSearchMultiEmptyScopes(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	retrieval := NewRetrievalService(store, lexvec.NewEmbedder(), lexvec.NewIndex())
	out, err := retrieval.SearchMulti(ctx, "anything", nil, 10)
	if err != nil {
		t.Fatalf("SearchMulti(nil scopes): %v", err)
	}
	if out == nil || out.Bundle == nil {
		t.Fatal("nil bundle")
	}
	if len(out.Bundle.Items) != 0 {
		t.Errorf("items = %d, want 0", len(out.Bundle.Items))
	}
}
