// Command core-causal-adjudicate re-adjudicates heuristic causal edges with
// the LLM CausalJudge (Mnemon-style: cheap keyword+overlap candidate discovery
// in RelationBuilder, LLM decides the edge).
//
// For every causal edge whose metadata.rule == causal_keyword_overlap:
//   - LLM judge says causal=true  -> keep edge, set weight to judge weight,
//     metadata: adjudicated=llm
//   - LLM judge says causal=false -> delete the edge
//
// Usage:
//
//	core-causal-adjudicate -db ~/.hippora/core.db -llm-base-url http://127.0.0.1:3425 \
//	  -llm-model auto/deepseek-v4.1-flash -workers 8
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/llmcore"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

func main() {
	db := flag.String("db", "", "Core database path")
	llmBaseURL := flag.String("llm-base-url", "http://127.0.0.1:3425", "LLM gateway base URL")
	llmModel := flag.String("llm-model", "auto/deepseek-v4.1-flash", "LLM model")
	llmTokenEnv := flag.String("llm-token-env", "HIPPORA_GATEWAY_TOKEN", "env var holding the gateway token")
	workers := flag.Int("workers", 8, "concurrent LLM judge calls")
	limit := flag.Int("limit", 0, "max causal edges to adjudicate (0 = all)")
	dryRun := flag.Bool("dry-run", false, "only report, do not modify edges")
	recheck := flag.Bool("recheck-adjudicated", false, "also re-judge edges already marked adjudicated=llm (e.g. switching judge model)")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "core-causal-adjudicate: -db is required")
		os.Exit(2)
	}
	if *workers < 1 {
		*workers = 1
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	client := llm.New(llm.Options{BaseURL: *llmBaseURL, Token: os.Getenv(*llmTokenEnv), Model: *llmModel, Timeout: 60 * time.Second, MaxRetries: 1})
	judge, err := llmcore.NewCausalJudge(client, 256)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Collect candidate heuristic causal edges (metadata.rule == causal_keyword_overlap).
	type item struct{ rel domain.MemoryRelation }
	items := make([]item, 0)
	var after domain.RelationID
	for {
		page, err := store.ListRelationsByType(ctx, domain.RelationCausal, after, 500)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(page) == 0 {
			break
		}
		for _, r := range page {
			after = r.ID
			if strings.TrimSpace(r.Metadata["rule"]) == "causal_keyword_overlap" &&
				(*recheck || strings.TrimSpace(r.Metadata["adjudicated"]) == "") {
				items = append(items, item{rel: r})
			}
		}
		if *limit > 0 && len(items) >= *limit {
			items = items[:*limit]
			break
		}
		if len(page) < 500 {
			break
		}
	}
	fmt.Printf("causal candidates to adjudicate: %d\n", len(items))

	var keep, drop, errs atomic.Int64
	var wg sync.WaitGroup
	ch := make(chan item)
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range ch {
				cause, err1 := store.GetMemory(ctx, it.rel.From)
				effect, err2 := store.GetMemory(ctx, it.rel.To)
				if err1 != nil || err2 != nil {
					errs.Add(1)
					continue
				}
				ok, w, err := judge.JudgeCausal(ctx, cause, effect)
				if err != nil {
					errs.Add(1)
					continue
				}
				if !ok {
					if !*dryRun {
						_ = store.DeleteRelation(ctx, it.rel.ID)
					}
					drop.Add(1)
					continue
				}
				if w <= 0 {
					w = 0.75
				}
				r := it.rel
				r.Weight = w
				md := map[string]string{}
				for k, v := range r.Metadata {
					md[k] = v
				}
				md["adjudicated"] = "llm"
				r.Metadata = md
				if !*dryRun {
					_ = store.UpdateRelation(ctx, r)
				}
				keep.Add(1)
			}
		}()
	}
	for _, it := range items {
		ch <- it
	}
	close(ch)
	wg.Wait()
	fmt.Printf("done: keep=%d drop=%d errors=%d (dry_run=%v)\n", keep.Load(), drop.Load(), errs.Load(), *dryRun)
}
