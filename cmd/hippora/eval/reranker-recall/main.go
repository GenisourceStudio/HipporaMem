// Command eval-reranker-recall reproduces the RET-005 cross-encoder admission
// measurement: bge-m3 vector candidates (top N) re-ranked by a local
// cross-encoder HTTP service (scripts/reranker_service.py). Read-only against
// the Core database; never changes the default retrieval path.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"hippora/internal/adapters/crossencoder"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	retrievaleval "hippora/internal/retrieval/evaluation"
)

const bgeInstruction = "为这个句子生成表示以用于检索相关文章："

type scopeFlags []string

func (s *scopeFlags) String() string     { return strings.Join(*s, ",") }
func (s *scopeFlags) Set(v string) error { *s = append(*s, v); return nil }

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
			for _, s := range scopes {
				if m.Scope == s {
					out = append(out, m)
					break
				}
			}
		}
		after = batch[len(batch)-1].ID
		if len(batch) < 500 {
			break
		}
	}
	return out, nil
}

func float64Vec(v interface{ Float32Values() []float32 }) []float64 {
	f := v.Float32Values()
	out := make([]float64, len(f))
	for i, x := range f {
		out[i] = float64(x)
	}
	return out
}

func main() {
	var rawScopes scopeFlags
	fs := flag.NewFlagSet("eval-reranker-recall", flag.ExitOnError)
	db := fs.String("db", "", "existing Core database (read-only)")
	dataset := fs.String("dataset", "", "retrieval dataset JSONL")
	kind := fs.String("dataset-kind", string(retrievaleval.DatasetKindHumanCurated), "dataset kind")
	ollamaURL := fs.String("ollama-url", ollama.DefaultBaseURL, "Ollama base URL")
	model := fs.String("model", "bge-m3", "embedding model for candidate recall")
	rerankURL := fs.String("rerank-url", "http://127.0.0.1:8765", "cross-encoder reranker service base URL")
	poolSize := fs.Int("pool", 100, "candidate pool size before rerank")
	topK := fs.Int("top-k", 10, "maximum results per query")
	cutoffs := fs.String("cutoffs", "1,5,10", "comma-separated evaluation cutoffs")
	cacheDir := fs.String("cache-dir", "", "optional directory to cache document vectors")
	out := fs.String("out", "", "optional JSON report path (refuses to overwrite)")
	timeout := fs.Duration("timeout", 2*time.Minute, "per-request timeout")
	fs.Var(&rawScopes, "scope", "visible Scope (repeatable)")
	fs.Parse(os.Args[1:])
	ctx := context.Background()
	if *db == "" || *dataset == "" {
		fmt.Fprintln(os.Stderr, "-db and -dataset are required")
		os.Exit(2)
	}
	if *out != "" {
		if _, err := os.Stat(*out); err == nil {
			fmt.Fprintln(os.Stderr, "report exists:", *out)
			os.Exit(2)
		}
	}
	var scopes []domain.Scope
	for _, s := range rawScopes {
		p := strings.SplitN(s, ":", 2)
		if len(p) != 2 {
			fmt.Fprintln(os.Stderr, "invalid scope:", s)
			os.Exit(2)
		}
		scopes = append(scopes, domain.Scope{Type: domain.ScopeType(p[0]), ID: p[1]})
	}
	dsFile, err := os.Open(*dataset)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ds, err := retrievaleval.LoadJSONL(dsFile)
	dsFile.Close()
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
		fmt.Fprintln(os.Stderr, "no memories in scopes")
		os.Exit(1)
	}

	emb := ollama.NewEmbedder(ollama.Options{BaseURL: *ollamaURL, Model: *model, Timeout: *timeout})
	if err := emb.Initialize(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rr, err := crossencoder.New(crossencoder.Options{BaseURL: *rerankURL, Timeout: *timeout})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	docs, err := loadOrEmbedDocs(ctx, emb, mems, *cacheDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	var predictions []retrievaleval.Prediction
	start := time.Now()
	for _, c := range ds.Cases {
		qv, err := emb.Embed(ctx, bgeInstruction+c.Query)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		q := float64Vec(qv.(interface{ Float32Values() []float32 }))
		type sc struct {
			i int
			s float64
		}
		ss := make([]sc, len(mems))
		for i := range mems {
			ss[i] = sc{i, cosine(q, docs[i])}
		}
		sort.Slice(ss, func(i, j int) bool { return ss[i].s > ss[j].s })
		n := *poolSize
		if n > len(ss) {
			n = len(ss)
		}
		cands := make([]domain.Memory, n)
		for i := 0; i < n; i++ {
			cands[i] = mems[ss[i].i]
		}
		ids, err := rr.Rerank(ctx, c.Query, cands)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		ranked := make([]string, 0, *topK)
		for i := 0; i < len(ids) && i < *topK; i++ {
			ranked = append(ranked, string(ids[i]))
		}
		predictions = append(predictions, retrievaleval.Prediction{CaseID: c.ID, RankedMemoryIDs: ranked})
	}
	var cutoffList []int
	for _, p := range strings.Split(*cutoffs, ",") {
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(p), "%d", &n); err == nil && n > 0 {
			cutoffList = append(cutoffList, n)
		}
	}
	report, err := retrievaleval.BuildReport(ds, predictions, retrievaleval.DatasetKind(*kind), cutoffList)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fp, _ := retrievaleval.DatasetFingerprint(ds)
	result := map[string]any{
		"schema_version": 1, "created_at": time.Now().UTC().Format(time.RFC3339),
		"environment": map[string]any{"goos": runtime.GOOS, "goarch": runtime.GOARCH, "num_cpu": runtime.NumCPU(), "go_version": runtime.Version()},
		"model":       map[string]any{"id": emb.ID(), "query_instruction": bgeInstruction},
		"reranker":    map[string]any{"endpoint": *rerankURL, "pool_size": *poolSize},
		"dataset":     map[string]any{"version": ds.Version, "kind": *kind, "fingerprint": fp, "queries": len(ds.Cases)},
		"corpus":      map[string]any{"active_memories": len(mems), "visible_scopes": scopes},
		"config":      map[string]any{"top_k": *topK, "cutoffs": cutoffList, "pool_size": *poolSize},
		"timings":     map[string]any{"total_ms": time.Since(start).Milliseconds()},
		"quality":     map[string]any{"reranked": report.Metrics},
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

func loadOrEmbedDocs(ctx context.Context, emb *ollama.Embedder, mems []domain.Memory, cacheDir string) ([][]float64, error) {
	name := strings.ReplaceAll(emb.ModelName(), ":", "_") + ".json"
	if cacheDir != "" {
		if b, err := os.ReadFile(cacheDir + "/" + name); err == nil {
			var v [][]float64
			if err := json.Unmarshal(b, &v); err == nil && len(v) == len(mems) {
				return v, nil
			}
		}
	}
	out := make([][]float64, len(mems))
	for i, m := range mems {
		v, err := emb.Embed(ctx, m.Content)
		if err != nil {
			return nil, err
		}
		out[i] = float64Vec(v.(interface{ Float32Values() []float32 }))
	}
	if cacheDir != "" {
		b, _ := json.Marshal(out)
		_ = os.WriteFile(cacheDir+"/"+name, b, 0o600)
	}
	return out, nil
}
