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

// TestLoCoMoRerankRecall measures evidence recall at various (topK, recallK)
// configurations against the real dataset and a live Ollama server. It is a
// measurement harness, not an assertion, so it never fails on recall values —
// it only guards against retrieval errors. Run with:
//
//	HIPPORA_RERANK_TEST=1 HIPPORA_OLLAMA_TEST=1 go test ./internal/eval -run TestLoCoMoRerankRecall -v
func TestLoCoMoRerankRecall(t *testing.T) {
	if os.Getenv("HIPPORA_RERANK_TEST") == "" {
		t.Skip("set HIPPORA_RERANK_TEST=1 to run the re-rank recall harness")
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
	c := convs[0]

	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	emb := ollama.NewEmbedder(ollama.Options{})
	idx := ollama.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	seedRunner := NewRunner(store, retrieval, app.NewVectorIndexer(emb, idx))
	if err := seedRunner.Seed(ctx, LoCoMoIngestSeeds(c)); err != nil {
		t.Fatal(err)
	}

	scopes := []app.Scope{
		{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerA), ProjectID: c.SampleID},
		{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerB), ProjectID: c.SampleID},
	}

	evidenceIDs := func(q LoCoMoQA) map[string]bool {
		m := map[string]bool{}
		for _, ev := range q.Evidence {
			m[LoCoMoMemoryID(c.SampleID, ev)] = true
		}
		return m
	}

	configs := []struct{ k, rk int }{
		{k: 10, rk: 0}, {k: 10, rk: 40}, {k: 10, rk: 80},
		{k: 20, rk: 0}, {k: 20, rk: 40}, {k: 20, rk: 80},
	}

	for _, cfg := range configs {
		runner := NewLoCoMoRunner(retrieval, nil, cfg.k)
		if cfg.rk > 0 {
			runner = runner.WithRerank(cfg.rk)
		}

		type tally struct{ hit, total int }
		byCat := map[int]*tally{}
		var hit, total int
		for _, q := range c.QA {
			// Reuse retrieve() then map contents back to IDs via the scope search.
			fetchK := cfg.k
			if cfg.rk > fetchK {
				fetchK = cfg.rk
			}
			seen := map[string]bool{}
			var cands []struct {
				id  string
				raw float64
			}
			for _, sc := range scopes {
				out, err := retrieval.Search(ctx, app.SearchInput{Query: q.Question, Scope: sc, TopK: fetchK})
				if err != nil {
					t.Fatalf("search: %v", err)
				}
				for _, it := range out.Bundle.Items {
					if seen[it.MemoryID] {
						continue
					}
					seen[it.MemoryID] = true
					cands = append(cands, struct {
						id  string
						raw float64
					}{it.MemoryID, it.RawSimilarity})
				}
			}
			if cfg.rk > cfg.k && len(cands) > cfg.k {
				// stable sort by raw desc, then truncate
				for i := 1; i < len(cands); i++ {
					for j := i; j > 0 && cands[j].raw > cands[j-1].raw; j-- {
						cands[j], cands[j-1] = cands[j-1], cands[j]
					}
				}
				cands = cands[:cfg.k]
			} else if len(cands) > cfg.k {
				cands = cands[:cfg.k]
			}

			ev := evidenceIDs(q)
			ok := false
			for _, cd := range cands {
				if ev[cd.id] {
					ok = true
					break
				}
			}
			if byCat[q.Category] == nil {
				byCat[q.Category] = &tally{}
			}
			byCat[q.Category].total++
			total++
			if ok {
				byCat[q.Category].hit++
				hit++
			}
		}

		var parts string
		for _, cat := range []int{1, 2, 3, 4} {
			if t2 := byCat[cat]; t2 != nil {
				parts += fmt.Sprintf("cat%d=%.2f ", cat, float64(t2.hit)/float64(t2.total))
			}
		}
		t.Logf("k=%-2d recall=%-3d overall=%.3f (%d/%d)  %s", cfg.k, cfg.rk, float64(hit)/float64(total), hit, total, parts)
	}
}
