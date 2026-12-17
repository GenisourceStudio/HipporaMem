// Command core-fts-repair rebuilds the derived memory_fts index from the
// canonical memories (INF-004 derived index repair). It wipes and recreates
// the FTS rows for non-deleted Memories; deleted Memories are never re-added.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlitecore"
)

func main() {
	dbPath := flag.String("db", "", "existing Core database (write — rebuilds memory_fts)")
	out := flag.String("out", "", "optional JSON report output path")
	flag.Parse()
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "core-fts-repair: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "core-fts-repair: open:", err)
		os.Exit(1)
	}
	defer store.Close()
	result, err := sqlitecore.RebuildFTS(ctx, store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "core-fts-repair:", err)
		os.Exit(1)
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
}
