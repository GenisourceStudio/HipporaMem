package eval

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// TestRetrieveSortsBySimilarityBeforeTruncating is a regression test.
//
// SearchMulti concatenates per-scope results and does NOT rank them globally,
// so retrieve() must sort by RawSimilarity before truncating to topK. A refactor
// once dropped that sort and halved the LoCoMo accuracy (65% -> 38%) while every
// unit test still passed, because nothing asserted on ordering.
func TestRetrieveSortsBySimilarityBeforeTruncating(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	indexer := app.NewVectorIndexer(emb, idx)

	// Two speakers; the strongly-matching turn lives in speaker B, which is
	// searched second. Without a global sort it would be pushed out.
	docs := []struct{ id, agent, content string }{
		{"m-a1", "a", "hello there how are you doing today"},
		{"m-a2", "a", "nice weather we are having"},
		{"m-b1", "b", "adoption agencies research adoption agencies adoption"},
	}
	for _, d := range docs {
		m := &domain.Memory{
			ID: domain.ID(d.id), AgentID: d.agent, ProjectID: "p",
			CognitiveType: "episodic", ContentCategory: "conversation_turn",
			Content: d.content, NormalizedContent: d.content,
			Status: domain.StatusActive, Confidence: 0.9, Importance: 0.8, CurrentVersion: 1,
		}
		if err := store.Memories().Create(ctx, m); err != nil {
			t.Fatal(err)
		}
		if err := indexer.IndexMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	conv := &LoCoMoConversation{SampleID: "p", SpeakerA: "a", SpeakerB: "b"}
	scopes := []app.Scope{
		{AgentID: "a", ProjectID: "p"},
		{AgentID: "b", ProjectID: "p"},
	}

	// topK=1 forces the decision: only the best-scoring turn may survive.
	r := NewLoCoMoRunner(retrieval, nil, 1)
	items, err := r.retrieve(ctx, conv, "adoption agencies", scopes...)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if items[0].content != "adoption agencies research adoption agencies adoption" {
		t.Errorf("top item = %q, want the speaker-B adoption turn (results were not sorted by similarity)",
			items[0].content)
	}
}

// TestRetrieveKeepsBothScopes is the second half of the same regression: the
// primary query must contribute candidates from EVERY scope before the global
// sort runs. A quota of fetchK let the first scope fill the pool and silently
// dropped the second speaker, which alone cost ~7 accuracy points.
func TestRetrieveKeepsBothScopes(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	indexer := app.NewVectorIndexer(emb, idx)

	// Speaker A has many filler turns; speaker B has the one relevant fact.
	// If A's list is allowed to exhaust the quota, B never gets considered.
	for i := 0; i < 40; i++ {
		m := &domain.Memory{
			ID: domain.ID("a-" + string(rune('a'+i%26)) + "-" + string(rune('0'+i/26))),
			AgentID: "a", ProjectID: "p",
			CognitiveType: "episodic", ContentCategory: "conversation_turn",
			Content: "filler turn about painting and art", NormalizedContent: "filler turn about painting and art",
			Status: domain.StatusActive, Confidence: 0.9, Importance: 0.8, CurrentVersion: 1,
		}
		if err := store.Memories().Create(ctx, m); err != nil {
			t.Fatal(err)
		}
		if err := indexer.IndexMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	needle := &domain.Memory{
		ID: "b-needle", AgentID: "b", ProjectID: "p",
		CognitiveType: "episodic", ContentCategory: "conversation_turn",
		Content: "I adopted a greyhound named Pixel", NormalizedContent: "I adopted a greyhound named Pixel",
		Status: domain.StatusActive, Confidence: 0.9, Importance: 0.8, CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, needle); err != nil {
		t.Fatal(err)
	}
	if err := indexer.IndexMemory(ctx, needle); err != nil {
		t.Fatal(err)
	}

	conv := &LoCoMoConversation{SampleID: "p", SpeakerA: "a", SpeakerB: "b"}
	scopes := []app.Scope{
		{AgentID: "a", ProjectID: "p"}, // searched first, many hits
		{AgentID: "b", ProjectID: "p"}, // searched second, the real answer
	}

	r := NewLoCoMoRunner(retrieval, nil, 3).WithRerank(80)
	items, err := r.retrieve(ctx, conv, "greyhound Pixel", scopes...)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, it := range items {
		if it.content == "I adopted a greyhound named Pixel" {
			found = true
		}
	}
	if !found {
		t.Errorf("speaker B's memory was dropped from the context: %v", contentsOf(items))
	}
}

func contentsOf(items []ctxItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.content
	}
	return out
}
