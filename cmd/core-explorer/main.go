// Command core-explorer is the read-only UX-002 Memory Explorer: paged,
// filtered browsing of Core Memories with bounded scopes/entity/relation
// summaries. It always emits JSON and never prints unbounded Memory bodies.
//
//	core-explorer -db <core.db> [-n N] [-offset N] [-type T] [-tag T]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/ux"
	"hippora/internal/ux/explorer"
)

const usageText = `core-explorer -db <core.db> [flags]
  -n N                 page size (default 20, max 500)
  -offset N            pagination offset
  -type / -status      filter by Memory type / status
  -scope-type / -scope-id  filter by scope
  -tag / -entity       filter by tag / entity substring
  -content-chars N     0 omits content, negative keeps full (default 120)
  -full                opt in to full Memory content
  -include-deleted     include logically deleted Memories
  -out F               write JSON to file`

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "core-explorer:", err)
		if ux.IsUsage(err) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("core-explorer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "existing Core database (read-only)")
	limit := fs.Int("n", 20, "maximum number of results")
	offset := fs.Int("offset", 0, "pagination offset")
	typeFilter := fs.String("type", "", "filter by memory type")
	scopeType := fs.String("scope-type", "", "filter by scope type")
	scopeID := fs.String("scope-id", "", "filter by scope ID")
	status := fs.String("status", "", "filter by lifecycle status")
	tag := fs.String("tag", "", "filter by tag substring")
	entity := fs.String("entity", "", "filter by entity substring")
	contentChars := fs.Int("content-chars", explorer.DefaultContentChars, "content characters (0 omits, negative keeps full)")
	full := fs.Bool("full", false, "show full Memory content")
	includeDeleted := fs.Bool("include-deleted", false, "include deleted Memories")
	out := fs.String("out", "", "optional output file")
	if err := fs.Parse(args); err != nil {
		return ux.Usage("parse flags: %v", err)
	}
	if strings.TrimSpace(*dbPath) == "" {
		return ux.Usage("-db is required")
	}
	if len(fs.Args()) != 0 {
		return ux.Usage("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if *full {
		*contentChars = -1
	}

	store, err := sqlitecore.OpenReadOnly(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	page, err := explorer.Browse(ctx, store, explorer.Filter{
		Type: *typeFilter, ScopeType: *scopeType, ScopeID: *scopeID, Status: *status,
		Tag: *tag, Entity: *entity, IncludeDeleted: *includeDeleted,
		Limit: *limit, Offset: *offset, ContentChars: *contentChars,
	})
	if err != nil {
		return err
	}
	rendered, err := ux.JSONString(page)
	if err != nil {
		return err
	}
	if *out != "" {
		return os.WriteFile(*out, []byte(rendered), 0o600)
	}
	_, err = io.WriteString(w, rendered)
	return err
}
