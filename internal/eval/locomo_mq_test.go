package eval

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
)

// TestMultiQueryCoverage compares evidence coverage of the real retrieve()
// path with and without multi-query, per category.
//
//	HIPPORA_COVERAGE_TEST=1 go test ./internal/eval -run TestMultiQueryCoverage -v
func TestMultiQueryCoverage(t *testing.T) {
	if os.Getenv("HIPPORA_COVERAGE_TEST") == "" {
		t.Skip("set HIPPORA_COVERAGE_TEST=1 to run the coverage harness")
	}
	const rel = "../../data/locomo/locomo10.json"
	if _, err := os.Stat(rel); err != nil {
		t.Skipf("dataset not present: %v", err)
	}

	ctx := context.Background()
	convs, err := LoadLoCoMo(rel, false)
	if err != nil {
		t.Fatal(err)
	}
	const sample = "conv-43"
	var conv *LoCoMoConversation
	for i := range convs {
		if convs[i].SampleID == sample {
			conv = &convs[i]
		}
	}
	if conv == nil {
		t.Fatalf("%s not found", sample)
	}

	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	emb := ollama.NewEmbedder(ollama.Options{})
	idx := ollama.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	seed := NewRunner(store, retrieval, app.NewVectorIndexer(emb, idx))
	if err := seed.Seed(ctx, LoCoMoIngestSeeds(*conv)); err != nil {
		t.Fatal(err)
	}

	scopes := []app.Scope{
		{AgentID: LoCoMoAgentID(conv.SampleID, conv.SpeakerA), ProjectID: conv.SampleID},
		{AgentID: LoCoMoAgentID(conv.SampleID, conv.SpeakerB), ProjectID: conv.SampleID},
	}

	// Map content back to memory IDs so coverage can be measured on ctxItem.
	// Memories are stored with NormalizedContent = collapsed whitespace, and the
	// runner returns the stored Content, so normalise both sides identically.
	contentToID := map[string]string{}
	for _, sm := range LoCoMoIngestSeeds(*conv) {
		contentToID[normWS(sm.Content)] = string(sm.ID)
	}

	type agg struct{ hit, total, full, q int }
	measure := func(r *LoCoMoRunner) map[int]*agg {
		stats := map[int]*agg{}
		for _, q := range conv.QA {
			if len(q.Evidence) == 0 {
				continue
			}
			items, err := r.retrieve(ctx, conv, q.Question, scopes...)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, it := range items {
				if id, ok := contentToID[normWS(it.content)]; ok {
					got[id] = true
				}
			}
			a := stats[q.Category]
			if a == nil {
				a = &agg{}
				stats[q.Category] = a
			}
			a.q++
			found := 0
			for _, ev := range q.Evidence {
				if got[LoCoMoMemoryID(conv.SampleID, ev)] {
					found++
				}
			}
			a.hit += found
			a.total += len(q.Evidence)
			if found == len(q.Evidence) {
				a.full++
			}
		}
		return stats
	}

	base := NewLoCoMoRunner(retrieval, nil, 20).WithRerank(80)
	withMQ := NewLoCoMoRunner(retrieval, nil, 20).WithRerank(80).WithMultiQuery(true)

	sb := measure(base)
	sm := measure(withMQ)

	fmt.Printf("\n%s evidence coverage via retrieve()\n", sample)
	fmt.Printf("  %-12s %-22s %-22s\n", "category", "single-query", "multi-query")
	for _, cat := range []int{4, 2, 1, 3} {
		a, b := sb[cat], sm[cat]
		if a == nil || b == nil || a.q == 0 {
			continue
		}
		fmt.Printf("  %-12s recall=%.2f full=%.2f   recall=%.2f full=%.2f\n",
			LoCoMoCategoryName(cat),
			float64(a.hit)/float64(a.total), float64(a.full)/float64(a.q),
			float64(b.hit)/float64(b.total), float64(b.full)/float64(b.q))
	}
}

// normWS collapses runs of whitespace so stored and returned content compare
// equal.
func normWS(s string) string { return strings.Join(strings.Fields(s), " ") }
