// Command eval runs the Stage 0 evaluation harness: it seeds a fixed retrieval
// dataset, runs each query through the retrieval service, and prints metrics
// (Precision@K, Recall@K, MRR, nDCG). See docs 09.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/eval"
)

func main() {
	k := flag.Int("k", 10, "top-K for metric computation")
	dbPath := flag.String("db", "", "optional SQLite path (default: temp in-memory file)")
	flag.Parse()

	ctx := context.Background()

	path := *dbPath
	if path == "" {
		dir, err := os.MkdirTemp("", "hippora-eval-*")
		if err != nil {
			fmt.Fprintln(os.Stderr, "mkdtemp:", err)
			os.Exit(1)
		}
		defer os.RemoveAll(dir)
		path = filepath.Join(dir, "eval.db")
	}

	store, err := sqlite.Open(ctx, path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open store:", err)
		os.Exit(1)
	}
	defer store.Close()

	embedder := lexvec.NewEmbedder()
	vectorIndex := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, embedder, vectorIndex)
	runner := eval.NewRunner(store, retrieval, app.NewVectorIndexer(embedder, vectorIndex))

	ds := eval.RetrievalV1()
	seeds := eval.RetrievalSeedsV1()
	scope := app.Scope{AgentID: "agent-1", ProjectID: "proj-1"}

	metrics, results, err := runner.Run(ctx, seeds, ds, scope, *k)
	if err != nil {
		fmt.Fprintln(os.Stderr, "eval run:", err)
		os.Exit(1)
	}

	eval.Report(os.Stdout, ds, metrics, *k, results)

	// Scope isolation (security: target zero violations, docs 09 §11).
	violations, err := runner.RunScopeIsolation(ctx, eval.ScopeIsolationV1(), scope)
	if err != nil {
		fmt.Fprintln(os.Stderr, "scope isolation:", err)
		os.Exit(1)
	}
	fmt.Printf("\n--- Scope isolation (scope=%s/%s) ---\n", scope.AgentID, scope.ProjectID)
	if len(violations) == 0 {
		fmt.Println("passed: no cross-scope leakage")
	} else {
		fmt.Printf("VIOLATIONS: %v\n", violations)
		os.Exit(1)
	}
}
