// Command core-vector-rebuild rebuilds the persisted vector namespace for a
// chosen Ollama embedding model (e.g. bge-m3) so the Core HTTP runtime can use
// it as a semantic retrieval route. It reads canonical Core Memories and only
// writes derived vectors for the given model namespace; other model namespaces
// are untouched.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
)

func main() {
	db := flag.String("db", "", "Core database path")
	model := flag.String("model", "bge-m3", "Ollama embedding model tag")
	base := flag.String("ollama-url", "http://127.0.0.1:11434", "Ollama base URL")
	batch := flag.Int("batch-size", 100, "rebuild page size")
	timeout := flag.Duration("timeout", 2*time.Minute, "per-request Ollama timeout")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "core-vector-rebuild: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()
	emb := ollama.NewEmbedder(ollama.Options{BaseURL: *base, Model: *model, Timeout: *timeout})
	if err := emb.Initialize(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bridge, err := vectorbridge.New(emb)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	index, err := sqlitevector.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer index.Close()
	adapter, err := vectorroute.New(bridge, index, store)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res, err := adapter.Rebuild(ctx, *batch)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("model=%s scanned=%d indexed=%d already_current_or_skipped=%d\n", emb.ID(), res.Scanned, res.Indexed, res.SkippedCurrentOrStale)
}
