// Command core-memory-quality scores Core Memories on deterministic,
// explainable quality dimensions (MEM-011). It is a read-only offline report.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/memoryquality"
)

type report struct {
	Aggregate memoryquality.Aggregate `json:"aggregate"`
	Scores    []memoryquality.Score   `json:"scores,omitempty"`
}

func main() {
	dbPath := flag.String("db", "", "existing Core database (read-only)")
	top := flag.Int("top", 0, "only emit the N lowest-scoring memories (0 = none)")
	out := flag.String("out", "", "optional JSON report path")
	flag.Parse()
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "core-memory-quality: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.OpenReadOnly(ctx, *dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()
	rep, err := run(ctx, store, *top)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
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

func run(ctx context.Context, store *sqlitecore.Store, top int) (report, error) {
	rep := report{}
	var after domain.MemoryID
	for {
		batch, err := sqlitecore.ExportMemories(ctx, store, after, 500, false)
		if err != nil {
			return rep, err
		}
		if len(batch) == 0 {
			break
		}
		for _, m := range batch {
			rep.Scores = append(rep.Scores, memoryquality.ScoreMemory(m))
		}
		after = batch[len(batch)-1].ID
		if len(batch) < 500 {
			break
		}
	}
	rep.Aggregate = memoryquality.Summarize(rep.Scores)
	if top > 0 && len(rep.Scores) > top {
		// partial selection: sort ascending by Overall and keep the lowest N
		for i := 0; i < len(rep.Scores); i++ {
			for j := i + 1; j < len(rep.Scores); j++ {
				if rep.Scores[j].Overall < rep.Scores[i].Overall {
					rep.Scores[i], rep.Scores[j] = rep.Scores[j], rep.Scores[i]
				}
			}
		}
		rep.Scores = rep.Scores[:top]
	} else if top == 0 {
		rep.Scores = nil
	}
	return rep, nil
}
