package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	eval "hippora/internal/eval"
	"hippora/internal/eval/locomocore"
)

// explainResult is the machine-readable output of -explain-question.
type explainResult struct {
	SampleID     string       `json:"sample_id"`
	Question     string       `json:"question"`
	Category     string       `json:"category"`
	Answer       string       `json:"answer,omitempty"`
	GoldEvidence []string     `json:"gold_evidence"`
	TopK         int          `json:"top_k"`
	Depth        int          `json:"explain_top"`
	HitAtTopK    bool         `json:"hit_at_top_k"`
	GoldRanks    []int        `json:"gold_ranks"` // 1-based rank per gold evidence at explain_top; 0 = absent
	Top          []explainHit `json:"top,omitempty"`
	// QA is populated when -qa is given: the single-question QA accuracy path.
	QA *explainQA `json:"qa,omitempty"`
}

type explainQA struct {
	Predicted string  `json:"predicted"`
	Correct   bool    `json:"correct"`
	Accuracy  float64 `json:"accuracy"` // 1 or 0 for this one question
}

type explainHit struct {
	Rank    int      `json:"rank"`
	DiaID   string   `json:"dia_id"`
	Text    string   `json:"text"`
	IsGold  bool     `json:"is_gold"`
	Matched []string `json:"matched_routes,omitempty"`
}

// runExplain seeds the given sample(s) into a temporary Core DB, builds the
// same retrieval configuration as the main evaluation (including optional
// vector route), runs the question, and reports where the gold evidence
// dia_ids rank. It answers "was this question's evidence recalled, and at
// what rank?" without needing a full eval run.
func runExplain(ctx context.Context, dataset, sample, question string, topK, depth int, vector, embedModel, embedURL string, asJSON bool, qa locomocore.QACompleter) error {
	convs, err := eval.LoadLoCoMo(dataset, false)
	if err != nil {
		return err
	}
	// find the target question (exact or substring match)
	var target *eval.LoCoMoQA
	var targetConv *eval.LoCoMoConversation
	for i := range convs {
		if sample != "" && convs[i].SampleID != sample {
			continue
		}
		for j := range convs[i].QA {
			q := &convs[i].QA[j]
			if q.Question == question || strings.Contains(strings.ToLower(q.Question), strings.ToLower(question)) {
				target = q
				targetConv = &convs[i]
				break
			}
		}
		if target != nil {
			break
		}
	}
	if target == nil {
		return fmt.Errorf("no LoCoMo question matched %q (sample=%q)", question, sample)
	}
	if sample == "" {
		sample = targetConv.SampleID
	}
	if depth <= 0 {
		depth = 200
	}
	if topK <= 0 {
		topK = 10
	}

	dir, err := os.MkdirTemp("", "hippora-locomo-explain-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dbPath := filepath.Join(dir, "loco.db")
	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	svc := coreapp.NewMemoryService(store, nil)

	var routes []ports.MemorySearchRoute
	var vr *vectorroute.Adapter
	switch vector {
	case "":
	case "lexvec", "ollama":
		var emb ports.VectorEmbedder
		if vector == "lexvec" {
			emb, err = vectorbridge.New(lexvec.NewEmbedder())
		} else {
			oe := ollama.NewEmbedder(ollama.Options{BaseURL: embedURL, Model: embedModel, Timeout: 2 * time.Minute})
			if err := oe.Initialize(ctx); err != nil {
				return fmt.Errorf("initialize Ollama embedder: %w", err)
			}
			emb, err = vectorbridge.New(oe)
		}
		if err != nil {
			return err
		}
		ix, err := sqlitevector.Open(ctx, dbPath)
		if err != nil {
			return err
		}
		defer ix.Close()
		vr, err = vectorroute.New(emb, ix, store)
		if err != nil {
			return err
		}
		routes = append(routes, vr)
	default:
		return fmt.Errorf("unsupported -vector %q (use lexvec, ollama, or empty)", vector)
	}
	retrieval, err := coreapp.NewRetrievalServiceWithRoutes(store, routes)
	if err != nil {
		return err
	}

	if _, err := locomocore.Seed(ctx, svc, *targetConv); err != nil {
		return err
	}
	if vr != nil {
		if _, err := vr.Rebuild(ctx, 200); err != nil {
			return err
		}
	}

	// Search at the requested depth; TopK caps returned items in the service.
	top := topK
	if depth > top {
		top = depth
	}
	res, err := retrieval.Search(ctx, coreapp.RetrievalInput{Query: target.Question, VisibleScopes: []domain.Scope{locomocore.Scope(targetConv.SampleID)}, TopK: top})
	if err != nil {
		return err
	}

	rankByDia := map[string]int{}
	for i, it := range res.Items {
		if dia := locomocore.DiaID(it.Memory); dia != "" {
			rankByDia[dia] = i + 1
		}
	}
	gold := append([]string(nil), target.Evidence...)
	ranks := make([]int, len(gold))
	hitAtTopK := false
	for i, dia := range gold {
		r := rankByDia[dia]
		ranks[i] = r
		if r > 0 && r <= topK {
			hitAtTopK = true
		}
	}

	var qaOut *explainQA
	if qa != nil {
		one := *targetConv
		one.QA = []eval.LoCoMoQA{*target}
		rep, err := locomocore.EvaluateQAWithOptions(ctx, retrieval, qa, one, locomocore.ContextOptions{TopK: topK})
		if err != nil {
			return err
		}
		if len(rep.Questions) == 1 {
			qaOut = &explainQA{Predicted: rep.Questions[0].Predicted, Correct: rep.Questions[0].Correct, Accuracy: rep.Accuracy}
		}
	}

	if asJSON {
		out := explainResult{SampleID: targetConv.SampleID, Question: target.Question, Category: eval.LoCoMoCategoryName(target.Category),
			Answer: target.Answer, GoldEvidence: gold, TopK: topK, Depth: top, HitAtTopK: hitAtTopK, GoldRanks: ranks, QA: qaOut}
		for i, it := range res.Items {
			if i >= 20 {
				break
			}
			h := explainHit{Rank: i + 1, DiaID: locomocore.DiaID(it.Memory), Text: it.Memory.Content, IsGold: contains(gold, locomocore.DiaID(it.Memory)), Matched: it.MatchedRoutes}
			out.Top = append(out.Top, h)
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}

	fmt.Printf("sample:   %s\n", targetConv.SampleID)
	fmt.Printf("question: %s\n", target.Question)
	fmt.Printf("category: %s\n", eval.LoCoMoCategoryName(target.Category))
	fmt.Printf("answer:   %s\n", target.Answer)
	fmt.Printf("gold evidence: %v\n", gold)
	fmt.Printf("rank at depth %d: %v (hit at top-%d: %v)\n", top, ranks, topK, hitAtTopK)
	if qaOut != nil {
		fmt.Printf("\nQA: correct=%v accuracy=%.2f\npredicted: %s\n", qaOut.Correct, qaOut.Accuracy, qaOut.Predicted)
	}
	fmt.Printf("\ntop %d results:\n", min(20, len(res.Items)))
	for i, it := range res.Items {
		if i >= 20 {
			break
		}
		dia := locomocore.DiaID(it.Memory)
		mark := ""
		if contains(gold, dia) {
			mark = "  <== GOLD"
		}
		txt := strings.TrimSpace(it.Memory.Content)
		if len(txt) > 70 {
			txt = txt[:70]
		}
		fmt.Printf("%3d  %-8s %s%s\n", i+1, dia, txt, mark)
	}
	return nil
}

func contains(items []string, v string) bool {
	for _, s := range items {
		if s == v {
			return true
		}
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
