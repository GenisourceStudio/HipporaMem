// Command eval-locomo-core runs the LoCoMo evidence-recall benchmark against
// the refactored Core retrieval pipeline (Core Storage + Core RetrievalService).
// It creates a fresh temporary Core SQLite database, seeds one or more LoCoMo
// conversations (episodic turns), then measures per-category evidence recall.
//
// Optional: -vector=ollama (or lexvec) adds the Core Vector Route on top of
// the FTS5 route to measure semantic retrieval.
//
// Explain one question (reproduce its evidence-recall verdict):
//
//	eval-locomo-core -explain-question "What would Caroline\'s political leaning likely be?" \
//	  -sample conv-26 -top-k 20 -explain-top 200 -vector ollama
//
// Prints the gold evidence dia_ids, their ranks at the requested depth (0 =
// absent), whether the evidence was hit at top-k, and the top-20 results.
// Add -explain-json for machine-readable output.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hippora/internal/adapters/kev"
	"hippora/internal/adapters/laya"
	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/llmcore"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/ports"
	eval "hippora/internal/eval"
	"hippora/internal/eval/locomocore"
)

func main() {
	dataset := flag.String("dataset", "data/locomo/locomo10.json", "LoCoMo JSON dataset path")
	sample := flag.String("sample", "", "optional single sample_id (e.g. conv-26); empty = all conversations")
	topK := flag.Int("top-k", 10, "retrieval TopK used for evidence recall")
	vector := flag.String("vector", "", "optional vector route provider: lexvec or ollama (empty = FTS5 only)")
	embedModel := flag.String("embed-model", ollama.DefaultModel, "Ollama embedding model when -vector=ollama")
	embedURL := flag.String("embed-url", ollama.DefaultBaseURL, "Ollama base URL when -vector=ollama")
	out := flag.String("out", "", "optional JSON report output path")
	evidenceMultiQuery := flag.Bool("evidence-multi-query", false, "evidence-recall: also retrieve rule-based query variants")
	qaMultiQuery := flag.Bool("qa-multi-query", false, "with -qa: also retrieve rule-based query variants (docs 18 §10.9)")
	qaLLMPlan := flag.Bool("qa-llm-plan", false, "with -qa: LLM-planned extra search queries + HyDE hypothetical answer (Mnemon System 2)")
	qaRerank := flag.Bool("qa-rerank", false, "with -qa: rerank the candidate set by cosine similarity (Core VectorCosineReranker)")
	qaRelationBuilder := flag.Bool("qa-relation-builder", false, "with -qa: build automatic weak edges (RelationBuilder) when seeding")
	qaIntentWeighting := flag.Bool("qa-intent-weighting", false, "with -qa: enable intent-weighted RRF (WHY/WHEN/ENTITY/GENERAL)")
	qa := flag.Bool("qa", false, "also run QA accuracy (answer+judge) using the Gateway LLM (needs -llm-*)")
	llmURL := flag.String("llm-base-url", "http://127.0.0.1:3425", "Gateway LLM base URL for -qa")
	llmModel := flag.String("llm-model", "auto/hy4flash-free", "Gateway LLM model for -qa")
	llmTokenEnv := flag.String("llm-token-env", "HIPPORA_GATEWAY_TOKEN", "env var holding the Gateway token for -qa")
	explainQuestion := flag.String("explain-question", "", "explain one LoCoMo question: seed, retrieve, and print dia_id ranks + gold evidence hit")
	explainTop := flag.Int("explain-top", 200, "with -explain-question: retrieval depth to search for the gold evidence")
	explainJSON := flag.Bool("explain-json", false, "with -explain-question: print machine-readable JSON")
	timeout := flag.Duration("timeout", 2*time.Hour, "overall evaluation timeout")
	qaConcurrency := flag.Int("qa-concurrency", 1, "parallel conversations for QA (1 = serial)")
	qaJev := flag.Bool("qa-jev", false, "use Jev-style LLM proposition judge instead of cosine reranker")
	qaJevWorkers := flag.Int("qa-jev-workers", 8, "concurrent judgments per wave for -qa-jev")
	qaJevProvider := flag.String("qa-jev-provider", "gateway", "Jev judge backend: gateway (validated) | ollama | kev | laya (local small models are experimental)")
	qaJevOllamaURL := flag.String("qa-jev-ollama-url", "http://127.0.0.1:11434", "Ollama base URL for -qa-jev-provider ollama")
	qaJevOllamaModel := flag.String("qa-jev-ollama-model", "", "Ollama model for -qa-jev-provider ollama (required)")
	qaJevKevURL := flag.String("qa-jev-kev-url", "http://127.0.0.1:8009", "Kev server base URL for -qa-jev-provider kev")
	qaJevKevModel := flag.String("qa-jev-kev-model", "kev-latest", "Kev model name for -qa-jev-provider kev")
	qaJevLayaURL := flag.String("qa-jev-laya-url", "http://127.0.0.1:8010", "Laya server base URL for -qa-jev-provider laya")
	qaJevLayaModel := flag.String("qa-jev-laya-model", "multilingual", "Laya model name for -qa-jev-provider laya")
	flag.Parse()
	evidenceMultiQueryFlag = *evidenceMultiQuery
	qaConcurrencyFlag = *qaConcurrency
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if *explainQuestion != "" {
		var qac locomocore.QACompleter
		if *qa {
			var token string
			if t := os.Getenv(*llmTokenEnv); t != "" {
				token = t
			}
			client := llm.New(llm.Options{BaseURL: *llmURL, Token: token, Model: *llmModel, Timeout: 120 * time.Second, MaxRetries: 1})
			qac = locomocore.LLMQA{Complete: func(ctx context.Context, system, prompt string, maxTokens int) (string, error) {
				res, err := client.CompleteNoThinking(ctx, system, []llm.Message{{Role: "user", Content: prompt}}, maxTokens)
				if err != nil {
					return "", err
				}
				return res.Text, nil
			}}
		}
		if err := runExplain(ctx, *dataset, *sample, *explainQuestion, *topK, *explainTop, *vector, *embedModel, *embedURL, *explainJSON, qac); err != nil {
			fmt.Fprintln(os.Stderr, "eval-locomo-core:", err)
			os.Exit(1)
		}
		return
	}
	report, err := run(ctx, *dataset, *sample, *topK, *vector, *embedModel, *embedURL)
	if err == nil && *qa {
		var qac locomocore.QACompleter
		var token string
		if t := os.Getenv(*llmTokenEnv); t != "" {
			token = t
		}
		client := llm.New(llm.Options{BaseURL: *llmURL, Token: token, Model: *llmModel, Timeout: 120 * time.Second, MaxRetries: 1})
		qac = locomocore.LLMQA{Complete: func(ctx context.Context, system, prompt string, maxTokens int) (string, error) {
			res, err := client.CompleteNoThinking(ctx, system, []llm.Message{{Role: "user", Content: prompt}}, maxTokens)
			if err != nil {
				return "", err
			}
			return res.Text, nil
		}}
		qaRelationBuilderFlag = *qaRelationBuilder
		qaIntentWeightingFlag = *qaIntentWeighting
		qaJevFlag = *qaJev
		qaJevWorkersFlag = *qaJevWorkers
		qaJevProviderFlag = *qaJevProvider
		qaJevOllamaURLFlag = *qaJevOllamaURL
		qaJevOllamaModelFlag = *qaJevOllamaModel
		qaJevKevURLFlag = *qaJevKevURL
		qaJevKevModelFlag = *qaJevKevModel
		qaJevLayaURLFlag = *qaJevLayaURL
		qaJevLayaModelFlag = *qaJevLayaModel
		qaLLMPlanFlag = *qaLLMPlan
		if *qaJev {
			qaJudgeClient = client
		}
		report.QA, err = runQA(ctx, *dataset, *sample, *topK, *vector, *embedModel, *embedURL, *qaMultiQuery, *qaRerank, qac)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "eval-locomo-core:", err)
		os.Exit(1)
	}
	encoded, _ := json.MarshalIndent(report, "", "  ")
	if *out == "" {
		fmt.Println(string(encoded))
		return
	}
	if err := os.WriteFile(*out, append(encoded, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "wrote", *out)
}

type sampleReport struct {
	SampleID   string                              `json:"sample_id"`
	Questions  int                                 `json:"questions"`
	TopK       int                                 `json:"top_k"`
	Vector     string                              `json:"vector"`
	Overall    locomocore.CategoryStats            `json:"overall"`
	ByCategory map[string]locomocore.CategoryStats `json:"by_category"`
}

type report struct {
	Dataset    string                              `json:"dataset"`
	TopK       int                                 `json:"top_k"`
	Vector     string                              `json:"vector"`
	Samples    []sampleReport                      `json:"samples"`
	Overall    locomocore.CategoryStats            `json:"overall"`
	ByCategory map[string]locomocore.CategoryStats `json:"by_category"`
	QA         *locomocore.QAReport                `json:"qa,omitempty"`
}

var evidenceMultiQueryFlag bool
var qaConcurrencyFlag int
var qaRelationBuilderFlag bool
var qaJevFlag bool
var qaJevWorkersFlag int
var qaJevProviderFlag string
var qaJevOllamaURLFlag string
var qaJevOllamaModelFlag string
var qaJevKevURLFlag string
var qaJevKevModelFlag string
var qaJevLayaURLFlag string
var qaJevLayaModelFlag string
var qaLLMPlanFlag bool
var qaJudgeClient *llm.Client
var qaIntentWeightingFlag bool

func run(ctx context.Context, dataset, sample string, topK int, vector, embedModel, embedURL string) (report, error) {
	convs, err := eval.LoadLoCoMo(dataset, false)
	if err != nil {
		return report{}, err
	}
	dbPath := filepath.Join(os.TempDir(), fmt.Sprintf("hippora-locomo-core-%d.db", time.Now().UnixNano()))
	defer os.RemoveAll(dbPath)

	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		return report{}, err
	}
	defer store.Close()

	svc := coreapp.NewMemoryService(store, nil)
	var routes []ports.MemorySearchRoute
	switch vector {
	case "":
		// FTS5 only (Core default)
	case "lexvec", "ollama":
		var emb ports.VectorEmbedder
		if vector == "lexvec" {
			b, err := vectorbridge.New(lexvec.NewEmbedder())
			if err != nil {
				return report{}, err
			}
			emb = b
		} else {
			oe := ollama.NewEmbedder(ollama.Options{BaseURL: embedURL, Model: embedModel, Timeout: 2 * time.Minute})
			if err := oe.Initialize(ctx); err != nil {
				return report{}, fmt.Errorf("initialize Ollama embedder: %w", err)
			}
			b, err := vectorbridge.New(oe)
			if err != nil {
				return report{}, err
			}
			emb = b
		}
		ix, err := sqlitevector.Open(ctx, dbPath)
		if err != nil {
			return report{}, err
		}
		defer ix.Close()
		vr, err := vectorroute.New(emb, ix, store)
		if err != nil {
			return report{}, err
		}
		routes = append(routes, vr)
		// Rebuild index for everything already seeded; rebuild is after seeding below.
	default:
		return report{}, fmt.Errorf("unsupported -vector %q (use lexvec, ollama, or empty)", vector)
	}

	retrieval, err := coreapp.NewRetrievalServiceWithRoutes(store, routes)
	if err != nil {
		return report{}, err
	}
	rep := report{Dataset: dataset, TopK: topK, Vector: vector, ByCategory: map[string]locomocore.CategoryStats{}}
	for _, conv := range convs {
		if sample != "" && conv.SampleID != sample {
			continue
		}
		if _, err := locomocore.Seed(ctx, svc, conv); err != nil {
			return report{}, err
		}
		if vector != "" {
			// Vector index is maintained by the route as MemoryVectorIndexer only if
			// wired; for the eval CLI rebuild explicitly after seeding.
			vr, ok := routes[0].(*vectorroute.Adapter)
			if ok {
				if _, err := vr.Rebuild(ctx, 200); err != nil {
					return report{}, err
				}
			}
		}
		r, err := locomocore.EvaluateWithOptions(ctx, retrieval, conv, locomocore.ContextOptions{TopK: topK, MultiQuery: evidenceMultiQueryFlag})
		if err != nil {
			return report{}, err
		}
		rep.Samples = append(rep.Samples, sampleReport{SampleID: conv.SampleID, Questions: r.Total, TopK: topK, Vector: vector, Overall: r.Overall, ByCategory: r.ByCategory})
		rep.Overall.Questions += r.Overall.Questions
		rep.Overall.EvidenceTotal += r.Overall.EvidenceTotal
		rep.Overall.EvidenceHit += r.Overall.EvidenceHit
		rep.Overall.Complete += r.Overall.Complete
		for n, st := range r.ByCategory {
			acc := rep.ByCategory[n]
			acc.Questions += st.Questions
			acc.EvidenceTotal += st.EvidenceTotal
			acc.EvidenceHit += st.EvidenceHit
			acc.Complete += st.Complete
			rep.ByCategory[n] = acc
		}
	}
	if rep.Overall.EvidenceTotal > 0 {
		rep.Overall.Recall = float64(rep.Overall.EvidenceHit) / float64(rep.Overall.EvidenceTotal)
	}
	if rep.Overall.Questions > 0 {
		rep.Overall.CompleteRate = float64(rep.Overall.Complete) / float64(rep.Overall.Questions)
	}
	for n, st := range rep.ByCategory {
		if st.EvidenceTotal > 0 {
			st.Recall = float64(st.EvidenceHit) / float64(st.EvidenceTotal)
		}
		if st.Questions > 0 {
			st.CompleteRate = float64(st.Complete) / float64(st.Questions)
		}
		rep.ByCategory[n] = st
	}
	return rep, nil
}

// runQA re-runs the LoCoMo conversations through Core retrieval and measures
// QA accuracy (answer from retrieved context + LLM judge) — separate pass
// because it needs the Gateway LLM and is much slower than evidence recall.
func runQA(ctx context.Context, dataset, sample string, topK int, vector, embedModel, embedURL string, multiQuery, rerank bool, qa locomocore.QACompleter) (*locomocore.QAReport, error) {
	convs, err := eval.LoadLoCoMo(dataset, false)
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(os.TempDir(), fmt.Sprintf("hippora-locomo-core-qa-%d.db", time.Now().UnixNano()))
	defer os.RemoveAll(dbPath)
	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	svc := coreapp.NewMemoryService(store, nil)
	var routes []ports.MemorySearchRoute
	var embForRerank ports.VectorEmbedder
	if vector != "" {
		var emb ports.VectorEmbedder
		if vector == "lexvec" {
			b, e := vectorbridge.New(lexvec.NewEmbedder())
			if e != nil {
				return nil, e
			}
			emb = b
		} else if vector == "ollama" {
			oe := ollama.NewEmbedder(ollama.Options{BaseURL: embedURL, Model: embedModel, Timeout: 2 * time.Minute})
			if e := oe.Initialize(ctx); e != nil {
				return nil, e
			}
			b, e := vectorbridge.New(oe)
			if e != nil {
				return nil, e
			}
			emb = b
		} else {
			return nil, fmt.Errorf("unsupported -vector %q", vector)
		}
		ix, e := sqlitevector.Open(ctx, dbPath)
		if e != nil {
			return nil, e
		}
		defer ix.Close()
		vr, e := vectorroute.New(emb, ix, store)
		if e != nil {
			return nil, e
		}
		routes = append(routes, vr)
		embForRerank = emb
	}
	if qaRelationBuilderFlag {
		rb := coreapp.NewRelationBuilder(store, nil, coreapp.DefaultRelationBuilderConfig()).
			WithFacetSearch(store).WithSourceRecordLookup(store)
		if embForRerank != nil {
			emb := embForRerank
			rb.WithEmbedder(func(ctx context.Context, text string) (ports.Vector, error) { return emb.Embed(ctx, text) })
		}
		svc.WithRelationBuilder(rb)
	}
	var reranker ports.MemoryReranker
	if qaJevFlag && strings.EqualFold(strings.TrimSpace(qaJevProviderFlag), "kev") {
		kj, e := kev.New(kev.Options{BaseURL: qaJevKevURLFlag, Model: qaJevKevModelFlag, Workers: qaJevWorkersFlag})
		if e != nil {
			return nil, e
		}
		reranker = ports.MemoryReranker(kj)
	} else if qaJevFlag && strings.EqualFold(strings.TrimSpace(qaJevProviderFlag), "laya") {
		lj, e := laya.New(laya.Options{BaseURL: qaJevLayaURLFlag, Model: qaJevLayaModelFlag, Workers: qaJevWorkersFlag})
		if e != nil {
			return nil, e
		}
		reranker = ports.MemoryReranker(lj)
	} else if qaJevFlag {
		jc := llmcore.DefaultPropositionJudgeConfig()
		if qaJevWorkersFlag > 0 {
			jc.Workers = qaJevWorkersFlag
		}
		var comp llmcore.Completer
		if strings.EqualFold(strings.TrimSpace(qaJevProviderFlag), "ollama") {
			if qaJevOllamaModelFlag == "" {
				return nil, fmt.Errorf("-qa-jev-ollama-model is required for ollama provider")
			}
			oc, e := ollama.NewJudgeClient(qaJevOllamaURLFlag, qaJevOllamaModelFlag, 60*time.Second)
			if e != nil {
				return nil, e
			}
			oc.BoolMode = true
			jc.BoolMode = true
			comp = oc
		} else {
			if qaJudgeClient == nil {
				return nil, fmt.Errorf("Jev gateway provider requires an LLM client")
			}
			comp = llmcore.GatewayCompleter{Client: qaJudgeClient}
		}
		judge, e := llmcore.NewPropositionJudge(comp, jc)
		if e != nil {
			return nil, e
		}
		reranker = ports.MemoryReranker(judge)
	} else if rerank {
		if len(routes) == 0 {
			return nil, fmt.Errorf("-qa-rerank requires -vector (the cosine reranker needs an embedder)")
		}
		rr, e := locomocore.NewVectorCosineReranker(embForRerank)
		if e != nil {
			return nil, e
		}
		reranker = rr
	}
	var retrieval *coreapp.RetrievalService
	if reranker != nil {
		retrieval, err = coreapp.NewRetrievalServiceWithRoutesAndReranker(store, routes, reranker)
	} else {
		retrieval, err = coreapp.NewRetrievalServiceWithRoutes(store, routes)
	}
	if err != nil {
		return nil, err
	}
	if qaIntentWeightingFlag {
		retrieval.WithIntentWeighting(true)
	}
	// Select conversations first, then seed all scopes sequentially (writes to
	// the shared store) before running QA in parallel across conversations.
	selected := make([]eval.LoCoMoConversation, 0, len(convs))
	for _, conv := range convs {
		if sample != "" && conv.SampleID != sample {
			continue
		}
		selected = append(selected, conv)
	}
	for _, conv := range selected {
		if _, err := locomocore.Seed(ctx, svc, conv); err != nil {
			return nil, err
		}
	}
	if len(routes) > 0 {
		if vr, ok := routes[0].(*vectorroute.Adapter); ok {
			if _, err := vr.Rebuild(ctx, 200); err != nil {
				return nil, err
			}
		}
	}
	agg := &locomocore.QAReport{ByCategory: map[string]locomocore.QATally{}}
	workers := qaConcurrencyFlag
	if workers < 1 {
		workers = 1
	}
	if workers > len(selected) {
		workers = len(selected)
	}
	if workers < 1 {
		workers = 1
	}
	type qaResult struct {
		report locomocore.QAReport
		err    error
	}
	jobs := make(chan eval.LoCoMoConversation)
	results := make(chan qaResult, len(selected))
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for conv := range jobs {
				var planner func(context.Context, string) []string
				if qaLLMPlanFlag {
					planner = makeLLMQueryPlanner(qaJudgeClient)
				}
				r, err := locomocore.EvaluateQAWithOptions(ctx, retrieval, qa, conv, locomocore.ContextOptions{TopK: topK, MultiQuery: multiQuery, QueryPlanner: planner})
				results <- qaResult{report: r, err: err}
			}
		}()
	}
	for _, conv := range selected {
		jobs <- conv
	}
	close(jobs)
	wg.Wait()
	close(results)
	for res := range results {
		if res.err != nil {
			return nil, res.err
		}
		r := res.report
		agg.Total += r.Total
		agg.Correct += r.Correct
		agg.Questions = append(agg.Questions, r.Questions...)
		for n, t := range r.ByCategory {
			a := agg.ByCategory[n]
			a.Questions += t.Questions
			a.Correct += t.Correct
			agg.ByCategory[n] = a
		}
	}
	if agg.Total > 0 {
		agg.Accuracy = float64(agg.Correct) / float64(agg.Total)
	}
	for n, t := range agg.ByCategory {
		if t.Questions > 0 {
			t.Accuracy = float64(t.Correct) / float64(t.Questions)
		}
		agg.ByCategory[n] = t
	}
	return agg, nil
}

// makeLLMQueryPlanner builds a System-2 query planner: it asks the LLM for
// short paraphrase queries and a HyDE hypothetical answer paragraph, returning
// them as extra search queries (merged with the original question).
func makeLLMQueryPlanner(client *llm.Client) func(context.Context, string) []string {
	if client == nil {
		return nil
	}
	system := `You are a search planner for a long conversation memory system. Given a question, produce:
1) three short search queries (paraphrases / sub-questions) that would find the evidence in stored dialogue records;
2) one hypothetical answer sentence (HyDE) that a correct answer might look like.
Return ONLY a JSON object: {"queries": ["...", "...", "..."], "hypothetical_answer": "..."}.`
	return func(ctx context.Context, question string) []string {
		res, err := client.CompleteNoThinking(ctx, system, []llm.Message{{Role: "user", Content: question}}, 256)
		if err != nil || res == nil {
			return nil
		}
		text := strings.TrimSpace(res.Text)
		text = strings.TrimPrefix(text, "```json")
		text = strings.TrimSuffix(text, "```")
		text = strings.TrimSpace(text)
		var parsed struct {
			Queries            []string `json:"queries"`
			HypotheticalAnswer string   `json:"hypothetical_answer"`
		}
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			return nil
		}
		out := make([]string, 0, len(parsed.Queries)+1)
		for i, q := range parsed.Queries {
			if i >= 3 {
				break
			}
			if s := strings.TrimSpace(q); s != "" {
				out = append(out, s)
			}
		}
		if h := strings.TrimSpace(parsed.HypotheticalAnswer); h != "" {
			out = append(out, h)
		}
		return out
	}
}
