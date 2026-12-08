package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/config"
	"hippora/internal/domain"
)

// verbatimSummaryModel produces one summary per turn without LLM calls, so the
// experiment isolates retrieval mechanics from summarization quality.
// It implements app.Model (CompleteSummary is the only method used).
type verbatimSummaryModel struct{ conv *LoCoMoConversation }

func (m *verbatimSummaryModel) Extract(context.Context, string) (*domain.ExtractionResult, app.Usage, error) {
	return &domain.ExtractionResult{}, app.Usage{}, nil
}
func (m *verbatimSummaryModel) Compare(context.Context, string, string) (domain.ResolutionKind, app.Usage, error) {
	return domain.ResolutionNew, app.Usage{}, nil
}
func (m *verbatimSummaryModel) ExtractEntities(context.Context, string) ([]domain.Entity, app.Usage, error) {
	return nil, app.Usage{}, nil
}
func (m *verbatimSummaryModel) Answer(context.Context, string, []string) (string, app.Usage, error) {
	return "", app.Usage{}, nil
}
func (m *verbatimSummaryModel) Judge(context.Context, string, string, string) (bool, app.Usage, error) {
	return false, app.Usage{}, nil
}
func (m *verbatimSummaryModel) CompleteSummary(_ context.Context, _, prompt string) (string, error) {
	type fact struct {
		Content string   `json:"content"`
		DiaIDs  []string `json:"dia_ids"`
	}
	var facts []fact
	for _, s := range m.conv.Sessions {
		for _, t := range s.Turns {
			if strings.Contains(prompt, t.DiaID) {
				facts = append(facts, fact{Content: t.Speaker + ": " + t.Text, DiaIDs: []string{t.DiaID}})
			}
		}
	}
	b, _ := jsonMarshalFactsLocal(facts)
	return string(b), nil
}

func jsonMarshalFactsLocal(f interface{}) ([]byte, error) {
	return json.Marshal(struct{ Facts interface{} `json:"facts"` }{f})
}

// TestSummaryVectorRecall compares evidence recall of raw-turn vector search
// vs summary vector search (docs 18 §10).
//
//	HIPPORA_SUMVEC_TEST=1 go test ./internal/eval -run TestSummaryVectorRecall -v
func TestSummaryVectorRecall(t *testing.T) {
	if os.Getenv("HIPPORA_SUMVEC_TEST") == "" {
		t.Skip("set HIPPORA_SUMVEC_TEST=1 to run the summary vector experiment")
	}
	const rel = "../../data/locomo/locomo10.json"
	if _, err := os.Stat(rel); err != nil {
		t.Skipf("dataset missing: %v", err)
	}

	ctx := context.Background()
	convs, err := LoadLoCoMo(rel, false)
	if err != nil { t.Fatal(err) }
	which := "conv-26"
	if len(os.Args) > 0 {
		for _, c := range convs {
			if c.SampleID == which { /* use */ }
		}
	}
	var conv *LoCoMoConversation
	for i := range convs { if convs[i].SampleID == which { conv = &convs[i] } }
	if conv == nil { t.Fatalf("%s not found", which) }

	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil { t.Fatal(err) }
	defer store.Close()

	// Build summaries into the DB. REAL=1 uses the LLM for genuine distillation.
	var sumModel app.Model
	if os.Getenv("HIPPORA_SUMVEC_REAL") == "1" {
		cfg, _, err := config.Load("")
		if err != nil { t.Fatal(err) }
		client := llm.New(llm.Options{
			BaseURL: cfg.Gateway.BaseURL, Token: cfg.Gateway.Token, Model: cfg.Gateway.Model,
			Timeout: 5 * time.Minute, MaxRetries: 3,
		})
		sumModel = app.NewModel(client)
	} else {
		sumModel = &verbatimSummaryModel{conv: conv}
	}
	svc := app.NewSummaryService(sumModel, store, app.UUID)
	n, err := svc.Generate(ctx, which, which, SummaryTurnsFromConversation(*conv))
	if err != nil { t.Fatal(err) }
	t.Logf("built %d verbatim summaries", n)

	emb := ollama.NewEmbedder(ollama.Options{})

	// Index A: raw turns.
	turnIdx := ollama.NewIndex()
	for _, sm := range LoCoMoIngestSeeds(*conv) {
		v, err := emb.Embed(ctx, sm.Content)
		if err != nil { t.Fatal(err) }
		_ = turnIdx.Put(ctx, domain.ID(sm.ID), v)
		_ = v
	}

	// Index B: summaries (content -> its dia_ids).
	sumIdx := ollama.NewIndex()
	summaries, err := store.Summaries().List(ctx, "", "")
	if err != nil { t.Fatal(err) }
	for _, s := range summaries {
		v, err := emb.Embed(ctx, s.Content)
		if err != nil { t.Fatal(err) }
		_ = sumIdx.Put(ctx, s.ID, v)
	}

	stats := map[string][2]int{}
	// Strategy A: raw turn vector top20.
	// Strategy B: summary vector top10 -> expand dia_ids.
	for _, q := range conv.QA {
		if len(q.Evidence) == 0 { continue }
		qv, err := emb.Embed(ctx, q.Question)
		if err != nil { t.Fatal(err) }

		// A
		hitsA, _ := turnIdx.Search(ctx, qv, 20, 0.0)
		gotA := map[string]bool{}
		for _, h := range hitsA { gotA[string(h.MemoryID)] = true }

		// B: summary hits -> dia_ids
		hitsB, _ := sumIdx.Search(ctx, qv, 10, 0.0)
		gotB := map[string]bool{}
		for _, h := range hitsB {
			for _, s := range summaries {
				if s.ID == h.MemoryID {
					for _, d := range s.DiaIDs {
						gotB[LoCoMoMemoryID(conv.SampleID, d)] = true
					}
				}
			}
		}

		for _, ev := range q.Evidence {
			mid := LoCoMoMemoryID(conv.SampleID, ev)
			a := stats["A:raw-turn"]; a[1]++; if gotA[mid] { a[0]++ }; stats["A:raw-turn"] = a
			b := stats["B:summary"]; b[1]++; if gotB[mid] { b[0]++ }; stats["B:summary"] = b
		}
	}

	fmt.Printf("\n%s evidence recall (vector search)\n", which)
	fmt.Printf("  summaries: %d\n", len(summaries))
	for _, k := range []string{"A:raw-turn", "B:summary"} {
		v := stats[k]
		fmt.Printf("  %-14s %3d/%3d = %.2f\n", k, v[0], v[1], float64(v[0])/float64(v[1]))
	}
}

