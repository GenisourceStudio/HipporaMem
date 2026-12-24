// Command core-integrity-audit runs the INF-003 read-only Core SQLite
// integrity audit: SQLite integrity/foreign-key checks, orphan relations /
// operations, FTS index drift and vector index revision drift.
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
	dbPath := flag.String("db", "", "existing Core database (read-only)")
	out := flag.String("out", "", "optional JSON report output path")
	flag.Parse()
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "core-integrity-audit: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.OpenReadOnly(ctx, *dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "core-integrity-audit: open:", err)
		os.Exit(1)
	}
	defer store.Close()
	rep, err := sqlitecore.AuditIntegrity(ctx, store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "core-integrity-audit:", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	if *out == "" {
		fmt.Println(string(b))
	} else if err := os.WriteFile(*out, append(b, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !rep.OK {
		os.Exit(1)
	}
}
