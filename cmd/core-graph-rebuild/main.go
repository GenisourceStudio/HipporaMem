// Command core-graph-rebuild backfills automatic weak edges
// (derived_from / related_to) for existing Memories using the RelationBuilder
// rules: same source record, entity co-occurrence, (optional) semantic
// similarity, temporal adjacency.
//
// Idempotent (UNIQUE(source,target,type) + skip). Can select rules by name.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/llmcore"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func main() {
	db := flag.String("db", "", "Core database path")
	rules := flag.String("rules", "derived,entity,temporal", "comma list: derived,entity,semantic,temporal,causal,narrative (semantic needs -embedder; causal uses -llm-* judge when set)")
	embedderName := flag.String("embedder", "", "optional embedder for semantic: lexvec | ollama")
	model := flag.String("model", "bge-m3", "Ollama embedding model tag (for -embedder ollama)")
	batch := flag.Int("batch-size", 200, "page size")
	llmBaseURL := flag.String("llm-base-url", "", "optional LLM gateway base URL for the causal judge")
	llmModel := flag.String("llm-model", "", "optional LLM model for the causal judge")
	llmTokenEnv := flag.String("llm-token-env", "HIPPORA_GATEWAY_TOKEN", "env var holding the LLM gateway token")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "core-graph-rebuild: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	want := map[string]bool{}
	for _, r := range strings.Split(*rules, ",") {
		if s := strings.TrimSpace(r); s != "" {
			want[s] = true
		}
	}
	cfg := application.DefaultRelationBuilderConfig()
	cfg.Enabled = true
	builder := application.NewRelationBuilder(store, nil, cfg).WithFacetSearch(store).WithSourceRecordLookup(store)

	if want["semantic"] && *embedderName != "" {
		var emb ports.VectorEmbedder
		switch strings.ToLower(*embedderName) {
		case "lexvec":
			bridged, err := vectorbridge.New(lexvec.NewEmbedder())
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			emb = bridged
		case "ollama":
			o := ollama.NewEmbedder(ollama.Options{BaseURL: "http://127.0.0.1:11434", Model: *model})
			if err := o.Initialize(ctx); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			bridged, err := vectorbridge.New(o)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			emb = bridged
		default:
			fmt.Fprintln(os.Stderr, "unsupported embedder", *embedderName)
			os.Exit(2)
		}
		builder.WithEmbedder(func(ctx context.Context, text string) (ports.Vector, error) { return emb.Embed(ctx, text) })
	}

	if strings.TrimSpace(*llmBaseURL) != "" && strings.TrimSpace(*llmModel) != "" {
		client := llm.New(llm.Options{BaseURL: *llmBaseURL, Token: os.Getenv(*llmTokenEnv), Model: *llmModel, Timeout: 60e9, MaxRetries: 1})
		if judge, err := llmcore.NewCausalJudge(client, 256); err == nil {
			builder.WithCausalJudge(judge)
			fmt.Println("causal judge enabled:", *llmModel)
		}
	}

	var after domain.MemoryID
	processed, created := 0, 0
	for {
		batchMem, err := store.ListMemoriesForVectorIndex(ctx, after, *batch)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(batchMem) == 0 {
			break
		}
		for i := range batchMem {
			m := batchMem[i]
			after = m.ID
			rels, err := builder.BuildFor(ctx, m)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			processed++
			created += len(rels)
		}
		fmt.Printf("processed %d memories, created %d edges\n", processed, created)
		if len(batchMem) < *batch {
			break
		}
	}
	fmt.Printf("done: processed=%d created=%d\n", processed, created)
}
