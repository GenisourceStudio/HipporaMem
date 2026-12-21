// Command eval-locomo parses the LoCoMo dataset (data/locomo/locomo10.json)
// and either prints statistics (default) or runs the end-to-end QA evaluation
// against the Flowrig gateway (-run). See docs 18.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/config"
	"hippora/internal/eval"
	"hippora/internal/storage"
)

func main() {
	path := flag.String("data", "data/locomo/locomo10.json", "path to locomo10.json")
	includeAdversarial := flag.Bool("adversarial", false, "include category 5 (adversarial) QA pairs")
	run := flag.Bool("run", false, "run end-to-end QA evaluation via the Flowrig gateway")
	topK := flag.Int("k", 10, "top-K retrieval for QA context (after re-rank)")
	recallK := flag.Int("recall-k", 0, "over-fetch width before re-ranking (0 = disabled; try 40)")
	concurrency := flag.Int("concurrency", 4, "parallel QA evaluations per conversation")
	multiQuery := flag.Bool("multi-query", false, "also retrieve subject/predicate query variants (helps multi-hop aggregation)")
	twoRound := flag.Bool("two-round", false, "stage-1 Reader loop: check evidence sufficiency and do one follow-up retrieval")
	useSummaries := flag.Bool("summaries", false, "build and retrieve a distilled summary index")
	limit := flag.Int("limit", 0, "max QA questions to evaluate (0 = all)")
	sample := flag.String("sample", "", "evaluate only this conversation (sample_id, e.g. conv-26); empty = all")
	out := flag.String("out", "", "write the full report (with per-question outcomes) as JSON to this path")
	outDir := flag.String("out-dir", "", "write one JSON report per conversation into this directory (-out writes the aggregate)")
	embedderKind := flag.String("embedder", "lexvec", "vector embedder: lexvec (local lexical baseline) or ollama (semantic)")
	embedModel := flag.String("embed-model", ollama.DefaultModel, "embedding model name when -embedder=ollama")
	embedURL := flag.String("embed-url", ollama.DefaultBaseURL, "Ollama base URL when -embedder=ollama")
	flag.Parse()

	convs, err := eval.LoadLoCoMo(*path, *includeAdversarial)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		os.Exit(1)
	}

	if *sample != "" {
		filtered := convs[:0]
		for _, c := range convs {
			if c.SampleID == *sample {
				filtered = append(filtered, c)
			}
		}
		convs = filtered
		if len(convs) == 0 {
			fmt.Fprintf(os.Stderr, "sample %q not found\n", *sample)
			os.Exit(1)
		}
	}

	if !*run {
		printStats(*path, convs)
		return
	}

	ctx := context.Background()
	cfg, _, err := config.Load("")
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}

	// Build the embedder once and reuse it across conversations: it is stateless
	// (an HTTP client + model name), and re-creating it would re-pay any warm-up.
	var embedder storage.Embedder
	newIndex := func() storage.VectorIndex { return nil }
	switch *embedderKind {
	case "ollama":
		oe := ollama.NewEmbedder(ollama.Options{BaseURL: *embedURL, Model: *embedModel})
		if err := oe.Initialize(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "initialize Ollama model identity:", err)
			os.Exit(1)
		}
		embedder = oe
		newIndex = func() storage.VectorIndex { return ollama.NewIndex() }
		logger0 := slog.New(slog.NewTextHandler(os.Stderr, nil))
		logger0.Info("using semantic embedder", "embedder", oe.ID(), "url", *embedURL)
	case "lexvec":
		embedder = lexvec.NewEmbedder()
		newIndex = func() storage.VectorIndex { return lexvec.NewIndex() }
	default:
		fmt.Fprintf(os.Stderr, "unknown -embedder %q (want lexvec|ollama)\n", *embedderKind)
		os.Exit(1)
	}

	client := llm.New(llm.Options{
		BaseURL:    cfg.Gateway.BaseURL,
		Token:      cfg.Gateway.Token,
		Model:      cfg.Gateway.Model,
		Timeout:    cfg.LLM.Timeout,
		MaxRetries: cfg.LLM.MaxRetries,
	})
	model := app.NewModel(client)

	if *recallK > 0 {
		logger1 := slog.New(slog.NewTextHandler(os.Stderr, nil))
		logger1.Info("re-rank enabled", "recall_k", *recallK, "top_k", *topK)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Aggregate across all conversations.
	agg := eval.NewAggregateReport()
	remaining := *limit

	for _, c := range convs {
		// Cap the number of QA questions if -limit is set (before evaluating).
		conv := c
		if remaining > 0 && len(conv.QA) > remaining {
			conv.QA = conv.QA[:remaining]
		}

		logger.Info("evaluating", "sample", conv.SampleID, "qa", len(conv.QA))

		// Each conversation gets its OWN store and vector index, torn down when
		// the iteration ends. Scope filtering already prevents cross-conversation
		// leakage, but physical isolation is stronger and keeps retrieval cost
		// flat: with a shared store the vector index would hold every turn of
		// every conversation, and its linear scan would slow down run over run
		// (docs 18 §10.6).
		rep, err := evaluateConversation(ctx, conv, embedder, newIndex(), model,
			*topK, *recallK, *concurrency, *multiQuery, *twoRound, *useSummaries)
		if err != nil {
			fmt.Fprintln(os.Stderr, "evaluate:", err)
			os.Exit(1)
		}

		// Per-conversation report, so runs are comparable one by one.
		if *outDir != "" {
			path := filepath.Join(*outDir, c.SampleID+".json")
			if err := writeJSONReport(path, rep); err != nil {
				fmt.Fprintln(os.Stderr, "write per-sample report:", err)
				os.Exit(1)
			}
			logger.Info("per-sample report written", "sample", c.SampleID, "path", path,
				"accuracy", rep.Score, "total", rep.Total, "correct", rep.Correct)
		}

		agg.Merge(rep)

		if remaining > 0 {
			remaining -= len(conv.QA)
			if remaining <= 0 {
				break
			}
		}
	}

	printReport(agg)

	if *out != "" {
		if err := writeJSONReport(*out, agg); err != nil {
			fmt.Fprintln(os.Stderr, "write report:", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "report written to %s\n", *out)
	}
}

// evaluateConversation builds a throwaway store + vector index for a single
// conversation, ingests its turns, runs the QA evaluation, and releases
// everything. Isolating each conversation keeps scope leakage structurally
// impossible and bounds the vector index to one conversation's turns.
func evaluateConversation(
	ctx context.Context,
	conv eval.LoCoMoConversation,
	embedder storage.Embedder,
	vectorIndex storage.VectorIndex,
	model app.Model,
	topK, recallK, concurrency int,
	multiQuery, twoRound, useSummaries bool,
) (eval.LoCoMoReport, error) {
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		return eval.LoCoMoReport{}, fmt.Errorf("open store: %w", err)
	}
	defer store.Close()
	defer vectorIndex.Close()

	retrieval := app.NewRetrievalService(store, embedder, vectorIndex)
	seedRunner := eval.NewRunner(store, retrieval, app.NewVectorIndexer(embedder, vectorIndex))

	if err := seedRunner.Seed(ctx, eval.LoCoMoIngestSeeds(conv)); err != nil {
		return eval.LoCoMoReport{}, fmt.Errorf("seed: %w", err)
	}

	// Build the distilled summary index via the app-layer service when requested.
	var summaryStore storage.SummaryRepository
	if useSummaries {
		svc := app.NewSummaryService(model, store, app.UUID)
		turns := eval.SummaryTurnsFromConversation(conv)
		n, err := svc.Generate(ctx, conv.SampleID, conv.SampleID, turns)
		if err != nil {
			return eval.LoCoMoReport{}, fmt.Errorf("build summaries: %w", err)
		}
		fmt.Fprintf(os.Stderr, "[%s] built %d summaries\n", conv.SampleID, n)
		summaryStore = store.Summaries()
	}

	runner := eval.NewLoCoMoRunner(retrieval, model, topK).
		WithConcurrency(concurrency).
		WithMultiQuery(multiQuery).
		WithTwoRound(twoRound).
		WithSummary(summaryStore)
	if recallK > 0 {
		runner = runner.WithRerank(recallK)
	}
	return runner.Run(ctx, conv)
}

func printStats(path string, convs []eval.LoCoMoConversation) {
	var sessions, turns, qa int
	catCount := map[int]int{}
	for _, c := range convs {
		sessions += len(c.Sessions)
		for _, s := range c.Sessions {
			turns += len(s.Turns)
		}
		for _, q := range c.QA {
			qa++
			catCount[q.Category]++
		}
	}

	fmt.Printf("Dataset: %s\n", path)
	fmt.Printf("Conversations: %d\n", len(convs))
	fmt.Printf("Sessions (non-empty): %d\n", sessions)
	fmt.Printf("Turns: %d\n", turns)
	fmt.Printf("QA pairs: %d\n", qa)
	fmt.Println("--- QA by category ---")
	keys := make([]int, 0, len(catCount))
	for k := range catCount {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		fmt.Printf("  category %d (%s): %d\n", k, eval.LoCoMoCategoryName(k), catCount[k])
	}

	fmt.Println("--- Conversations ---")
	for _, c := range convs {
		fmt.Printf("  %s: %s <-> %s, %d sessions, %d QA\n",
			c.SampleID, c.SpeakerA, c.SpeakerB, len(c.Sessions), len(c.QA))
	}
}

func writeJSONReport(path string, r eval.LoCoMoReport) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func printReport(r eval.LoCoMoReport) {
	fmt.Printf("--- LoCoMo QA evaluation ---\n")
	fmt.Printf("Total questions: %d\n", r.Total)
	fmt.Printf("Correct: %d\n", r.Correct)
	fmt.Printf("Overall accuracy: %.4f\n", r.Accuracy())
	fmt.Println("--- Accuracy by category ---")
	for _, cat := range []int{
		eval.LoCoMoCatSingleHop,
		eval.LoCoMoCatTemporal,
		eval.LoCoMoCatMultiHop,
		eval.LoCoMoCatOpenDomain,
	} {
		name := eval.LoCoMoCategoryName(cat)
		t := r.ByCat[name]
		// A category with no questions prints "-" rather than 0.00%, which would
		// read as a score; low-sample rows are marked because their percentage is
		// dominated by one or two answers (docs 18 §10.7).
		acc, known := r.CategoryAccuracyKnown(cat)
		score := "-"
		if known {
			score = fmt.Sprintf("%.4f", acc)
			if r.CategoryLowConfidence(cat) {
				score += fmt.Sprintf("  (low n; needs >=%d questions)", eval.MinReliableSamples)
			}
		}
		fmt.Printf("  %-11s (%d): %d/%d = %s\n", name, cat, t.Correct, t.Total, score)
	}
}
