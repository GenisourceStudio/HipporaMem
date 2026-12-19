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

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	"hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
)

func main() {
	db := flag.String("db", "", "Core database path")
	once := flag.Bool("once", false, "run one tick and exit")
	interval := flag.Duration("interval", time.Minute, "tick interval")
	batch := flag.Int("batch-size", 100, "memories per scan page")
	tasksFlag := flag.String("tasks", "", "comma list (dedup,conflict,consolidation,lifecycle,index,reinforce); default lifecycle,index")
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
	memories := coreapp.NewMemoryService(store, nil)

	enabled := worker.TaskConfig{Lifecycle: true, Index: true}
	if *tasksFlag != "" {
		enabled = parseTasks(*tasksFlag)
	}

	env := worker.Env{
		Store: store, Cursor: store, Memories: memories,
		Dreaming:    sqlitedreaming.Open(store.SQLHandle()),
		IndexRunner: sqlitecore.NewIndexRunner(store),
		Reinforcer:  &worker.AccessReinforcer{Memories: memories, Store: store, MinAccessCount: 3},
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
	if enabled.Reinforce {
		w = w.WithLowFrequencyTasks(&worker.ReinforceTask{})
	}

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
