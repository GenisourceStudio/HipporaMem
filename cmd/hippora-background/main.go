// Command hippora-background runs the unified Background Worker: one process,
// one cursor, pluggable tasks (dedup, conflict, consolidation, lifecycle,
// index maintenance, reinforcement).
//
// Usage:
//
//	hippora-background -db <path> -once     # one tick (tests / cron)
//	hippora-background -db <path>           # ticker loop
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/ports"
)

func main() {
	db := flag.String("db", "", "Core database path")
	once := flag.Bool("once", false, "run one tick and exit")
	interval := flag.Duration("interval", time.Minute, "tick interval")
	batch := flag.Int("batch-size", 100, "memories per scan page")
	tasksFlag := flag.String("tasks", "", "comma list (dedup,conflict,consolidation,lifecycle,index,reinforce); default lifecycle,index")
	embeddingProvider := flag.String("embedding-provider", "", "optional vector indexer provider: lexvec | ollama (keeps vector index in sync after lifecycle changes)")
	embeddingModel := flag.String("embedding-model", "bge-m3", "Ollama embedding model tag")
	ollamaURL := flag.String("ollama-url", "http://127.0.0.1:11434", "Ollama base URL")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "hippora-background: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	var vectorIndexer ports.MemoryVectorIndexer
	var closeIndex func()
	if strings.TrimSpace(*embeddingProvider) != "" {
		idx, ad, err := openBackgroundVectorIndexer(ctx, *db, strings.TrimSpace(*embeddingProvider), *embeddingModel, *ollamaURL, store)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		vectorIndexer = ad
		closeIndex = func() { _ = idx.Close() }
	}
	if closeIndex != nil {
		defer closeIndex()
	}

	var memories *coreapp.MemoryService
	if vectorIndexer != nil {
		memories = coreapp.NewMemoryService(store, nil, vectorIndexer)
	} else {
		memories = coreapp.NewMemoryService(store, nil)
	}

	enabled := worker.TaskConfig{Lifecycle: true, Index: true}
	if *tasksFlag != "" {
		enabled = parseTasks(*tasksFlag)
	}

	env := worker.Env{
		Store: store, Cursor: store, Memories: memories,
		Dreaming:    sqlitedreaming.Open(store.SQLHandle()),
		IndexRunner: sqlitecore.NewIndexRunner(store),
		Logger:      slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}
	tasks := make([]worker.Task, 0)
	if enabled.Dedup {
		tasks = append(tasks, &worker.DedupTask{})
	}
	if enabled.Conflict {
		tasks = append(tasks, &worker.ConflictTask{})
	}
	if enabled.Consolidation {
		tasks = append(tasks, &worker.ConsolidationTask{})
	}
	if enabled.Lifecycle {
		tasks = append(tasks, &worker.LifecycleTask{})
	}
	globals := make([]worker.GlobalTask, 0)
	if enabled.Index {
		globals = append(globals, &worker.IndexTask{})
	}
	w := worker.New(worker.Config{Interval: *interval, BatchSize: *batch}, env, tasks, globals)
	// NOTE: access_count-based reinforcement was rejected (no open-source
	// precedent; self-reinforcing). ReinforceTask exists but stays disabled
	// until an evidence-based (external signal) Reinforcer is supplied.
	_ = enabled.Reinforce

	if *once {
		outs, err := w.RunOnce(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("one tick: %d outcomes\n", len(outs))
		return
	}
	if err := w.Start(ctx); err != nil && err != context.Canceled {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parseTasks(raw string) worker.TaskConfig {
	cfg := worker.TaskConfig{}
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		switch p {
		case "dedup":
			cfg.Dedup = true
		case "conflict":
			cfg.Conflict = true
		case "consolidation":
			cfg.Consolidation = true
		case "lifecycle":
			cfg.Lifecycle = true
		case "index":
			cfg.Index = true
		case "reinforce":
			cfg.Reinforce = true
		}
	}
	return cfg
}

func splitComma(s string) []string {
	out := []string{}
	cur := ""
	for _, r := range s {
		if r == ',' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		if r == ' ' || r == '\t' {
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// openBackgroundVectorIndexer builds the sqlitevector index + vectorroute
// adapter (implements ports.MemoryVectorIndexer) so that lifecycle status
// changes (Restore -> active) re-index the vector and do not leave drift.
func openBackgroundVectorIndexer(ctx context.Context, dbPath, providerName, model, ollamaURL string, store *sqlitecore.Store) (*sqlitevector.Index, *vectorroute.Adapter, error) {
	var bridge *vectorbridge.Bridge
	switch strings.ToLower(providerName) {
	case "lexvec":
		b, err := vectorbridge.New(lexvec.NewEmbedder())
		if err != nil {
			return nil, nil, err
		}
		bridge = b
	case "ollama":
		e := ollama.NewEmbedder(ollama.Options{BaseURL: ollamaURL, Model: model})
		if err := e.Initialize(ctx); err != nil {
			return nil, nil, err
		}
		b, err := vectorbridge.New(e)
		if err != nil {
			return nil, nil, err
		}
		bridge = b
	default:
		return nil, nil, fmt.Errorf("unsupported embedding provider %q", providerName)
	}
	idx, err := sqlitevector.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, err
	}
	ad, err := vectorroute.New(bridge, idx, store)
	if err != nil {
		_ = idx.Close()
		return nil, nil, err
	}
	return idx, ad, nil
}
