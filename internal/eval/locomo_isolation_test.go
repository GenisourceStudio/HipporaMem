package eval

import (
	"context"
	"strings"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
)

// TestConversationIsolationAcrossSeparateStores documents and guards the
// evaluation harness's isolation model: each conversation is evaluated in its
// own store + vector index. Even when the same words appear in two
// conversations, a scoped query in conversation A must never surface a turn
// from conversation B, because B's memories were never ingested here.
func TestConversationIsolationAcrossSeparateStores(t *testing.T) {
	ctx := context.Background()

	convA := LoCoMoConversation{
		SampleID: "conv-a", SpeakerA: "Alice", SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, DateTime: "1 January 2023", Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I adopted a greyhound named Pixel"},
		}}},
	}
	convB := LoCoMoConversation{
		SampleID: "conv-b", SpeakerA: "Alice", SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, DateTime: "1 January 2024", Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I adopted a greyhound named Pixel"}, // identical text
		}}},
	}

	// Same speaker names and identical text: only the sample_id differs — the
	// worst case for accidental cross-conversation mixing.
	runInFreshStore := func(c LoCoMoConversation) []string {
		store, err := sqlite.Open(ctx, ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()

		emb := lexvec.NewEmbedder()
		idx := lexvec.NewIndex()
		retrieval := app.NewRetrievalService(store, emb, idx)
		seed := NewRunner(store, retrieval, app.NewVectorIndexer(emb, idx))
		if err := seed.Seed(ctx, LoCoMoIngestSeeds(c)); err != nil {
			t.Fatal(err)
		}

		out, err := retrieval.SearchMulti(ctx, "greyhound", []app.Scope{{
			AgentID:   LoCoMoAgentID(c.SampleID, c.SpeakerA),
			ProjectID: c.SampleID,
		}}, 10)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(out.Bundle.Items))
		for _, it := range out.Bundle.Items {
			ids = append(ids, it.MemoryID)
		}
		return ids
	}

	idsA := runInFreshStore(convA)
	idsB := runInFreshStore(convB)

	if len(idsA) == 0 || len(idsB) == 0 {
		t.Fatalf("expected results in both stores, got A=%v B=%v", idsA, idsB)
	}
	for _, id := range idsA {
		if !strings.HasPrefix(id, "conv-a:") {
			t.Errorf("store A returned a foreign memory: %q", id)
		}
	}
	for _, id := range idsB {
		if !strings.HasPrefix(id, "conv-b:") {
			t.Errorf("store B returned a foreign memory: %q", id)
		}
	}
}

// TestScopeFilterStillGuardsSharedStore proves the defence-in-depth claim used
// to justify the isolation change: even with both conversations in ONE store,
// the scope filter prevents leakage. This keeps the isolation requirement a
// performance/structure choice rather than a correctness crutch.
func TestScopeFilterStillGuardsSharedStore(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	convA := LoCoMoConversation{
		SampleID: "conv-a", SpeakerA: "Alice", SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I adopted a greyhound named Pixel"},
		}}},
	}
	convB := LoCoMoConversation{
		SampleID: "conv-b", SpeakerA: "Alice", SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I adopted a greyhound named Pixel"},
		}}},
	}

	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	seed := NewRunner(store, retrieval, app.NewVectorIndexer(emb, idx))
	if err := seed.Seed(ctx, LoCoMoIngestSeeds(convA)); err != nil {
		t.Fatal(err)
	}
	if err := seed.Seed(ctx, LoCoMoIngestSeeds(convB)); err != nil {
		t.Fatal(err)
	}

	out, err := retrieval.SearchMulti(ctx, "greyhound", []app.Scope{{
		AgentID:   LoCoMoAgentID(convA.SampleID, convA.SpeakerA),
		ProjectID: convA.SampleID,
	}}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range out.Bundle.Items {
		if !strings.HasPrefix(it.MemoryID, "conv-a:") {
			t.Errorf("scope filter leaked a foreign memory: %q", it.MemoryID)
		}
	}
}
