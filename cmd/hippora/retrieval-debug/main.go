// Command core-retrieval-debug prints the content-free RET-006 retrieval trace
// for one Core query (UX-003). It exposes routes, candidate/filter counts,
// fusion, graph expansion, reranking, selected IDs, token budget and latency —
// never the query text or any Memory body.
//
//	core-retrieval-debug -db <core.db> -query <text> [-scopes personal,project:p1]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/ux"
	"hippora/internal/ux/explorer"
	"hippora/internal/ux/retrievaldebug"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "core-retrieval-debug:", err)
		if ux.IsUsage(err) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("core-retrieval-debug", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "existing Core database (read-only)")
	query := fs.String("query", "", "retrieval query (never written to output)")
	scopesFlag := fs.String("scopes", "", "comma-separated visible scopes (default: all scopes in DB)")
	topK := fs.Int("topk", 10, "final result count")
	candidateLimit := fs.Int("candidate-limit", 0, "per-route candidate limit (0 uses Core default)")
	tokenBudget := fs.Int("token-budget", 0, "context token budget (0 = unlimited)")
	asOf := fs.String("as-of", "", "RFC3339 valid-time instant")
	includeArchived := fs.Bool("include-archived", false, "include archived Memories")
	noGraph := fs.Bool("no-graph", false, "disable graph expansion")
	out := fs.String("out", "", "optional output file")
	if err := fs.Parse(args); err != nil {
		return ux.Usage("parse flags: %v", err)
	}
	if strings.TrimSpace(*dbPath) == "" || strings.TrimSpace(*query) == "" {
		return ux.Usage("-db and -query are required")
	}
	if len(fs.Args()) != 0 {
		return ux.Usage("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	var asOfTime *time.Time
	if *asOf != "" {
		parsed, err := time.Parse(time.RFC3339, *asOf)
		if err != nil {
			return ux.Usage("invalid -as-of: %v", err)
		}
		asOfTime = &parsed
	}

	store, err := sqlitecore.OpenReadOnly(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	scopes := []domain.Scope{}
	if strings.TrimSpace(*scopesFlag) == "" {
		scopes, err = explorer.AllScopes(ctx, store)
	} else {
		scopes, err = parseScopes(*scopesFlag)
	}
	if err != nil {
		return err
	}

	trace, err := retrievaldebug.Trace(ctx, store, retrievaldebug.Options{
		Query: *query, Scopes: scopes, IncludeArchived: *includeArchived, AsOf: asOfTime,
		DisableGraphExpansion: *noGraph, TopK: *topK, CandidateLimit: *candidateLimit, TokenBudget: *tokenBudget,
	})
	if err != nil {
		return err
	}
	payload, err := ux.JSONString(trace)
	if err != nil {
		return err
	}
	if err := retrievaldebug.EnsureContentFree([]byte(payload), *query); err != nil {
		return err
	}
	if *out != "" {
		return os.WriteFile(*out, []byte(payload), 0o600)
	}
	_, err = io.WriteString(w, payload)
	return err
}

func parseScopes(value string) ([]domain.Scope, error) {
	parts := strings.Split(value, ",")
	out := make([]domain.Scope, 0, len(parts))
	for _, part := range parts {
		scope, err := explorer.ParseScope(part)
		if err != nil {
			return nil, fmt.Errorf("invalid scope %q: %w", part, err)
		}
		out = append(out, scope)
	}
	return out, nil
}
