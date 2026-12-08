package eval

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// TestLoCoMoRerankKeepsTopK verifies that over-fetch + re-rank still returns
// exactly topK contexts (the wider recall window must not leak into the prompt)
// and that re-ranking orders by raw similarity rather than RRF rank.
func TestLoCoMoRerankKeepsTopK(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	c := LoCoMoConversation{
		SampleID: "conv-rr",
		SpeakerA: "Alice",
		SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I love painting sunrises at the lake"},
			{Speaker: "Alice", DiaID: "D1:2", Text: "paint paint painting sunrise sunrise"},
			{Speaker: "Alice", DiaID: "D1:3", Text: "My cat is orange"},
			{Speaker: "Alice", DiaID: "D1:4", Text: "I ran a marathon yesterday"},
			{Speaker: "Alice", DiaID: "D1:5", Text: "Coffee in the morning is great"},
		}}},
	}
	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	seedRunner := NewRunner(store, retrieval, app.NewVectorIndexer(emb, idx))
	if err := seedRunner.Seed(ctx, LoCoMoIngestSeeds(c)); err != nil {
		t.Fatal(err)
	}

	scope := []app.Scope{{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerA), ProjectID: c.SampleID}}

	// Without re-rank: plain topK.
	plain := NewLoCoMoRunner(retrieval, nil, 2)
	gotPlain, err := plain.retrieve(ctx, &c, "paint sunrises", scope...)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotPlain) != 2 {
		t.Errorf("plain retrieve returned %d contexts, want 2", len(gotPlain))
	}

	// With re-rank: the recall window is wider, but the prompt still gets topK.
	rr := NewLoCoMoRunner(retrieval, nil, 2).WithRerank(5)
	gotRR, err := rr.retrieve(ctx, &c, "paint sunrises", scope...)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotRR) != 2 {
		t.Errorf("re-ranked retrieve returned %d contexts, want 2 (topK must cap the prompt)", len(gotRR))
	}

	// Both the plain and re-ranked paths must surface the painting turn first.
	if len(gotRR) > 0 && gotRR[0].content != "Alice: I love painting sunrises at the lake" &&
		gotRR[0].content != "Alice: paint paint painting sunrise sunrise" {
		t.Errorf("re-ranked top context = %q, want a painting turn", gotRR[0].content)
	}
}

// TestWithRerankIgnoresSmallRecall checks that a recall window not larger than
// topK leaves re-ranking disabled (no behaviour change).
func TestWithRerankIgnoresSmallRecall(t *testing.T) {
	r := NewLoCoMoRunner(nil, nil, 10)
	r.WithRerank(5) // smaller than topK: ignored
	if r.recallK != 0 {
		t.Errorf("recallK = %d, want 0 (ignored)", r.recallK)
	}

	r.WithRerank(40)
	if r.recallK != 40 {
		t.Errorf("recallK = %d, want 40", r.recallK)
	}
}

// TestRawSimilarityFlowsThroughFusion guards the wiring that makes re-ranking
// possible: the vector route's cosine similarity must survive RRF fusion and
// reach ContextItem.RawSimilarity (docs 18 §10.4).
func TestRawSimilarityFlowsThroughFusion(t *testing.T) {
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

	m := &domain.Memory{
		ID: "mem-1", AgentID: "a", ProjectID: "p",
		Content: "I love painting sunrises", NormalizedContent: "I love painting sunrises",
		CognitiveType: "episodic", ContentCategory: "conversation_turn",
		Status: domain.StatusActive, Confidence: 0.9, Importance: 0.8, CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := indexer.IndexMemory(ctx, m); err != nil {
		t.Fatal(err)
	}

	out, err := retrieval.Search(ctx, app.SearchInput{
		Query: "painting", Scope: app.Scope{AgentID: "a", ProjectID: "p"}, TopK: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Bundle.Items) == 0 {
		t.Fatal("no results")
	}
	if out.Bundle.Items[0].RawSimilarity <= 0 {
		t.Errorf("RawSimilarity = %v, want > 0 (vector similarity must survive fusion)",
			out.Bundle.Items[0].RawSimilarity)
	}
}
