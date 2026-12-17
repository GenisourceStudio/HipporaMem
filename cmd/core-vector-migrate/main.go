// Command core-vector-migrate manages embedding model namespaces in the Core
// vector index (INF-008). It supports read-only list and explicit delete of
// one model namespace; deletion does not touch other models.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlitevector"
)

func main() {
	dbPath := flag.String("db", "", "existing Core database (with vector index)")
	action := flag.String("action", "list", "list or delete")
	model := flag.String("model", "", "model namespace to delete")
	flag.Parse()
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "core-vector-migrate: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	ix, err := sqlitevector.Open(ctx, *dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer ix.Close()
	switch *action {
	case "list":
		models, err := ix.ListModels(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(map[string]any{"models": models}, "", "  ")
		fmt.Println(string(b))
	case "delete":
		if *model == "" {
			fmt.Fprintln(os.Stderr, "core-vector-migrate delete: -model is required")
			os.Exit(2)
		}
		removed, err := ix.DeleteModel(ctx, *model)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(map[string]any{"model": *model, "removed": removed}, "", "  ")
		fmt.Println(string(b))
	default:
		fmt.Fprintln(os.Stderr, "unknown action; use list or delete")
		os.Exit(2)
	}
}
