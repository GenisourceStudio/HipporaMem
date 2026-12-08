package eval

import (
	"context"
	"fmt"
	"os"
	"testing"

	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
)

// TestLoCoMoEvidenceCoverage measures, per category, how many of a question's
// gold evidence turns land in the retrieved context. Multi-hop questions need
// 3+ evidence turns on average, so partial recall is the expected failure mode.
//
//	HIPPORA_COVERAGE_TEST=1 go test ./internal/eval -run TestLoCoMoEvidenceCoverage -v
func TestLoCoMoEvidenceCoverage(t *testing.T) {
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
			break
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

	type agg struct{ hit, total, full, questions int }
	stats := map[int]*agg{}
	statsMQ := map[int]*agg{}

	for _, q := range conv.QA {
		if len(q.Evidence) == 0 {
			continue
		}
		// Replicate the runner's retrieve(): over-fetch, THEN sort by raw
		// similarity before truncating. Sorting is mandatory because
		// SearchMulti returns scopes concatenated, not globally ranked.
		out, err := retrieval.SearchMulti(ctx, q.Question, scopes, 80)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		type cand struct {
			id  string
			raw float64
		}
		var cands []cand
		for _, it := range out.Bundle.Items {
			if seen[it.MemoryID] {
				continue
			}
			seen[it.MemoryID] = true
			cands = append(cands, cand{it.MemoryID, it.RawSimilarity})
		}
		// sort desc by raw
		for i := 1; i < len(cands); i++ {
			for j := i; j > 0 && cands[j].raw > cands[j-1].raw; j-- {
				cands[j], cands[j-1] = cands[j-1], cands[j]
			}
		}
		if len(cands) > 20 {
			cands = cands[:20]
		}
		got := map[string]bool{}
		for _, c := range cands {
			got[c.id] = true
		}

		a := stats[q.Category]
		if a == nil {
			a = &agg{}
			stats[q.Category] = a
		}
		a.questions++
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

		// Same measurement with multi-query variants merged in.
		pool := map[string]float64{}
		for _, query := range append([]string{q.Question}, multiHopQueryVariants(q.Question)...) {
			o2, err := retrieval.SearchMulti(ctx, query, scopes, 80)
			if err != nil {
				t.Fatal(err)
			}
			for _, it := range o2.Bundle.Items {
				if prev, ok := pool[it.MemoryID]; !ok || it.RawSimilarity > prev {
					pool[it.MemoryID] = it.RawSimilarity
				}
			}
		}
		type kv struct {
			id  string
			raw float64
		}
		var all []kv
		for id, raw := range pool {
			all = append(all, kv{id, raw})
		}
		for i := 1; i < len(all); i++ {
			for j := i; j > 0 && all[j].raw > all[j-1].raw; j-- {
				all[j], all[j-1] = all[j-1], all[j]
			}
		}
		if len(all) > 20 {
			all = all[:20]
		}
		gotMQ := map[string]bool{}
		for _, c := range all {
			gotMQ[c.id] = true
		}
		foundMQ := 0
		for _, ev := range q.Evidence {
			if gotMQ[LoCoMoMemoryID(conv.SampleID, ev)] {
				foundMQ++
			}
		}
		b := statsMQ[q.Category]
		if b == nil {
			b = &agg{}
			statsMQ[q.Category] = b
		}
		b.questions++
		b.hit += foundMQ
		b.total += len(q.Evidence)
		if foundMQ == len(q.Evidence) {
			b.full++
		}
	}

	fmt.Printf("\n%s evidence coverage (top-20 after re-rank)\n", sample)
	fmt.Printf("  %-12s %-24s %-24s\n", "category", "single-query", "multi-query")
	for _, cat := range []int{4, 2, 1, 3} {
		a, b := stats[cat], statsMQ[cat]
		if a == nil || b == nil {
			continue
		}
		fmt.Printf("  %-12s recall=%.2f full=%.2f      recall=%.2f full=%.2f\n",
			LoCoMoCategoryName(cat),
			float64(a.hit)/float64(a.total), float64(a.full)/float64(a.questions),
			float64(b.hit)/float64(b.total), float64(b.full)/float64(b.questions))
	}
}
