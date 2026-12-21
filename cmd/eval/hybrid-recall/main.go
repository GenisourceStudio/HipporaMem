// Command eval-hybrid-recall reproduces the RET-005 admission measurement:
// weighted multi-model embedding fusion plus character-bigram lexical bonus.
// It is read-only against the Core database and never changes the default
// retrieval path.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	retrievaleval "hippora/internal/retrieval/evaluation"
	"hippora/internal/retrieval/hybrid"
)

const (
	bgeInstruction = "为这个句子生成表示以用于检索相关文章："
	qwenPrefix     = "query: "
)

type scopeFlags []string

func (s *scopeFlags) String() string     { return strings.Join(*s, ",") }
func (s *scopeFlags) Set(v string) error { *s = append(*s, v); return nil }

type options struct {
	DBPath, DatasetPath, DatasetKind, OllamaURL, Out, CacheDir string
	Scopes                                                     []domain.Scope
	TopK                                                       int
	Cutoffs                                                    []int
	Alpha                                                      float64
	Timeout                                                    time.Duration
	BGEModel, QwenModel                                        string
}

type latencySummary struct {
	Samples int     `json:"samples"`
	MeanMS  float64 `json:"mean_ms"`
	P95MS   float64 `json:"p95_ms"`
}

func summarize(ds []time.Duration) latencySummary {
	if len(ds) == 0 {
		return latencySummary{}
	}
	copyDs := append([]time.Duration(nil), ds...)
	sortDurations(copyDs)
	sum := float64(0)
	for _, d := range ds {
		sum += float64(d.Milliseconds())
	}
	return latencySummary{Samples: len(ds), MeanMS: sum / float64(len(ds)), P95MS: float64(copyDs[int(math.Ceil(0.95*float64(len(copyDs))))-1].Milliseconds())}
}

func sortDurations(ds []time.Duration) {
	for i := 1; i < len(ds); i++ {
		for j := i; j > 0 && ds[j] < ds[j-1]; j-- {
			ds[j], ds[j-1] = ds[j-1], ds[j]
		}
	}
}

func parseScopes(raw []string) ([]domain.Scope, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("at least one -scope is required")
	}
	var out []domain.Scope
	for _, s := range raw {
		parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid scope %q (want type:id)", s)
		}
		scope := domain.Scope{Type: domain.ScopeType(parts[0]), ID: parts[1]}
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		out = append(out, scope)
	}
	return out, nil
}

func parseCutoffs(raw string) []int {
	var out []int
	for _, p := range strings.Split(raw, ",") {
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(p), "%d", &n); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func loadDataset(path string) (retrievaleval.Dataset, error) {
	f, err := os.Open(path)
	if err != nil {
		return retrievaleval.Dataset{}, err
	}
	defer f.Close()
	return retrievaleval.LoadJSONL(f)
}

func loadMemories(ctx context.Context, dbPath string, scopes []domain.Scope) ([]domain.Memory, error) {
	store, err := sqlitecore.OpenReadOnly(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	var out []domain.Memory
	var after domain.MemoryID
	for {
		batch, err := store.ListMemoriesForVectorIndex(ctx, after, 500)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, m := range batch {
			if m.Status != domain.MemoryActive {
				continue
			}
			visible := false
			for _, s := range scopes {
				if m.Scope == s {
					visible = true
					break
				}
			}
			if visible {
				out = append(out, m)
			}
		}
		after = batch[len(batch)-1].ID
		if len(batch) < 500 {
			break
		}
	}
	return out, nil
}

func float64Vector(v interface{ Float32Values() []float32 }) []float64 {
	f := v.Float32Values()
	out := make([]float64, len(f))
	for i, x := range f {
		out[i] = float64(x)
	}
	return out
}

func cosine(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var d, na, nb float64
	for i := range a {
		d += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return d / math.Sqrt(na*nb)
}

func cachePath(dir, model string) string {
	return filepath.Join(dir, strings.ReplaceAll(model, ":", "_")+".json")
}

func embedDocs(ctx context.Context, e *ollama.Embedder, mems []domain.Memory, cacheDir string) ([][]float64, error) {
	if cacheDir != "" {
		if b, err := os.ReadFile(cachePath(cacheDir, e.ModelName())); err == nil {
			var vectors [][]float64
			if err := json.Unmarshal(b, &vectors); err == nil && len(vectors) == len(mems) {
				return vectors, nil
			}
		}
	}
	out := make([][]float64, len(mems))
	for i, m := range mems {
		v, err := e.Embed(ctx, m.Content)
		if err != nil {
			return nil, err
		}
		out[i] = float64Vector(v.(interface{ Float32Values() []float32 }))
	}
	if cacheDir != "" {
		_ = os.MkdirAll(cacheDir, 0o700)
		b, _ := json.Marshal(out)
		_ = os.WriteFile(cachePath(cacheDir, e.ModelName()), b, 0o600)
	}
	return out, nil
}

func main() {
	var rawScopes scopeFlags
	fs := flag.NewFlagSet("eval-hybrid-recall", flag.ExitOnError)
	db := fs.String("db", "", "existing Core database (read-only)")
	dataset := fs.String("dataset", "", "retrieval dataset JSONL with relevant_memory_ids")
	kind := fs.String("dataset-kind", string(retrievaleval.DatasetKindHumanCurated), "synthetic or human_curated")
	ollamaURL := fs.String("ollama-url", ollama.DefaultBaseURL, "Ollama base URL")
	bgeModel := fs.String("bge-model", "bge-m3", "semantic model (query gets the zh retrieval instruction)")
	qwenModel := fs.String("qwen-model", "qwen3-embedding", "second semantic model (query gets query: prefix)")
	topK := fs.Int("top-k", 10, "maximum results per query")
	cutoffs := fs.String("cutoffs", "1,5,10", "comma-separated evaluation cutoffs")
	alpha := fs.Float64("alpha", 0.1, "character-bigram lexical bonus coefficient")
	cacheDir := fs.String("cache-dir", "", "optional directory to cache document vectors by model name")
	out := fs.String("out", "", "optional JSON report path (refuses to overwrite)")
	timeout := fs.Duration("timeout", 2*time.Minute, "per-request Ollama timeout")
	fs.Var(&rawScopes, "scope", "visible Scope (repeatable): personal, project:<id>, or agent_private:<id>")
	fs.Parse(os.Args[1:])
	ctx := context.Background()
	if *db == "" || *dataset == "" {
		fmt.Fprintln(os.Stderr, "-db and -dataset are required")
		os.Exit(2)
	}
	scopes, err := parseScopes(rawScopes)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *alpha < 0 || *alpha > 0.5 {
		fmt.Fprintln(os.Stderr, "-alpha must be within [0,0.5]")
		os.Exit(2)
	}
	if *out != "" {
		if _, err := os.Stat(*out); err == nil {
			fmt.Fprintln(os.Stderr, "report already exists:", *out)
			os.Exit(2)
		}
	}

	ds, err := loadDataset(*dataset)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	mems, err := loadMemories(ctx, *db, scopes)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(mems) == 0 {
		fmt.Fprintln(os.Stderr, "no active memories in visible scopes")
		os.Exit(1)
	}

	bge := ollama.NewEmbedder(ollama.Options{BaseURL: *ollamaURL, Model: *bgeModel, Timeout: *timeout})
	qwen := ollama.NewEmbedder(ollama.Options{BaseURL: *ollamaURL, Model: *qwenModel, Timeout: *timeout})
	if err := bge.Initialize(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := qwen.Initialize(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	start := time.Now()
	bgeDocs, err := embedDocs(ctx, bge, mems, *cacheDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	qwenDocs, err := embedDocs(ctx, qwen, mems, *cacheDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	cfg := hybrid.Config{Weights: map[string]float64{*bgeModel: 0.7, *qwenModel: 0.3}, Alpha: *alpha}
	var predictions []retrievaleval.Prediction
	var lat []time.Duration
	for _, c := range ds.Cases {
		bq, err := bge.Embed(ctx, bgeInstruction+c.Query)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		qq, err := qwen.Embed(ctx, qwenPrefix+c.Query)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		bs := map[string]float64{}
		qs := map[string]float64{}
		bv := float64Vector(bq.(interface{ Float32Values() []float32 }))
		qv := float64Vector(qq.(interface{ Float32Values() []float32 }))
		for i, m := range mems {
			bs[string(m.ID)] = cosine(bv, bgeDocs[i])
			qs[string(m.ID)] = cosine(qv, qwenDocs[i])
		}
		cands := make([]hybrid.Candidate, len(mems))
		for i, m := range mems {
			cands[i] = hybrid.Candidate{ID: string(m.ID), Content: m.Content}
		}
		ids, err := hybrid.Rank(c.Query, cands, map[string]map[string]float64{*bgeModel: bs, *qwenModel: qs}, cfg, *topK)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		predictions = append(predictions, retrievaleval.Prediction{CaseID: c.ID, RankedMemoryIDs: ids})
		lat = append(lat, time.Since(start))
	}
	report, err := retrievaleval.BuildReport(ds, predictions, retrievaleval.DatasetKind(*kind), parseCutoffs(*cutoffs))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fingerprint, _ := retrievaleval.DatasetFingerprint(ds)
	result := map[string]any{
		"schema_version": 1,
		"created_at":     time.Now().UTC().Format(time.RFC3339),
		"environment":    map[string]any{"goos": runtime.GOOS, "goarch": runtime.GOARCH, "num_cpu": runtime.NumCPU(), "go_version": runtime.Version()},
		"models":         map[string]any{*bgeModel: map[string]any{"id": bge.ID(), "query_instruction": bgeInstruction}, *qwenModel: map[string]any{"id": qwen.ID(), "query_prefix": qwenPrefix}},
		"dataset":        map[string]any{"version": ds.Version, "kind": *kind, "fingerprint": fingerprint, "queries": len(ds.Cases)},
		"corpus":         map[string]any{"active_memories": len(mems), "visible_scopes": scopes},
		"config":         map[string]any{"top_k": *topK, "cutoffs": parseCutoffs(*cutoffs), "weights": cfg.Weights, "alpha": *alpha},
		"timings":        map[string]any{"embedding_and_ranking": summarize(lat), "total_ms": time.Since(start).Milliseconds()},
		"quality":        map[string]any{"hybrid": report.Metrics},
	}
	b, _ := json.MarshalIndent(result, "", "  ")
	if *out == "" {
		fmt.Println(string(b))
		return
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "wrote", *out)
}
