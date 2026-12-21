// Command core-inspector is the Core-backed, read-only memory inspector
// (UX-001). It replaces the legacy hippora-inspector: every command opens the
// Core database read-only, exposes stable Core Memory IDs and source refs, and
// never reads raw Session payloads or edits/deletes data.
//
//	core-inspector list   -db <core.db> [filters] [-json]
//	core-inspector show   -db <core.db> <memory-id> [-json]
//	core-inspector search -db <core.db> <query> [-scopes personal,project:p1] [-json]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/ux"
	"hippora/internal/ux/explorer"
)

const usageText = `hippora inspect <list|show|search> [flags]
  list   [-n N] [-offset N] [-type T] [-scope-type T] [-scope-id ID] [-status S]
         [-tag T] [-entity E] [-content-chars N] [-full] [-include-deleted] [-json] [-out F]
  show   <memory-id> [-content-chars N] [-full] [-json] [-out F]
  search <query> [-scopes personal,project:id] [-n N] [-content-chars N] [-full] [-json] [-out F]
  Common: -db <core.db> (required)`

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "core-inspector:", err)
		if ux.IsUsage(err) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) error {
	if len(args) == 0 {
		return ux.Usage("%s", usageText)
	}
	command := args[0]
	switch command {
	case "list", "show", "get", "search":
	default:
		return ux.Usage("unknown command %q; %s", command, usageText)
	}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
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
	includeArchived := fs.Bool("include-archived", false, "include archived Memories in search")
	scopesFlag := fs.String("scopes", "", "comma-separated visible scopes (default: all scopes in DB)")
	asJSON := fs.Bool("json", false, "emit JSON instead of a table")
	out := fs.String("out", "", "optional output file")
	if err := fs.Parse(reorderArgs(args[1:])); err != nil {
		return ux.Usage("parse flags: %v", err)
	}
	if strings.TrimSpace(*dbPath) == "" {
		return ux.Usage("-db is required")
	}
	if *full {
		*contentChars = -1
	}
	if visited(fs, "content-chars") && *full {
		return ux.Usage("-full and -content-chars are mutually exclusive")
	}

	store, err := sqlitecore.OpenReadOnly(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	positional := fs.Args()
	var payload any
	switch command {
	case "list":
		if len(positional) != 0 {
			return ux.Usage("list takes no positional arguments")
		}
		payload, err = explorer.Browse(ctx, store, explorer.Filter{
			Type: *typeFilter, ScopeType: *scopeType, ScopeID: *scopeID, Status: *status,
			Tag: *tag, Entity: *entity, IncludeDeleted: *includeDeleted,
			Limit: *limit, Offset: *offset, ContentChars: *contentChars,
		})
	case "show", "get":
		if len(positional) != 1 {
			return ux.Usage("show requires exactly one memory ID")
		}
		payload, err = explorer.Get(ctx, store, positional[0], *contentChars)
	case "search":
		if len(positional) != 1 {
			return ux.Usage("search requires exactly one query")
		}
		var scopes []domain.Scope
		if strings.TrimSpace(*scopesFlag) == "" {
			scopes, err = explorer.AllScopes(ctx, store)
		} else {
			scopes, err = parseScopes(*scopesFlag)
		}
		if err == nil {
			payload, err = explorer.Search(ctx, store, positional[0], scopes, *limit, *contentChars, *includeArchived)
		}
	}
	if err != nil {
		return err
	}

	var rendered string
	if *asJSON {
		rendered, err = ux.JSONString(payload)
	} else {
		rendered = renderHuman(command, payload)
	}
	if err != nil {
		return err
	}
	if *out != "" {
		return os.WriteFile(*out, []byte(rendered), 0o600)
	}
	_, err = io.WriteString(w, rendered)
	return err
}

func visited(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// reorderArgs lets flags appear before or after the positional memory ID/query,
// matching the documented "show <id> [-json]" style.
var valueFlags = map[string]bool{
	"db": true, "n": true, "offset": true, "type": true, "scope-type": true,
	"scope-id": true, "status": true, "tag": true, "entity": true,
	"content-chars": true, "scopes": true, "out": true,
}

func reorderArgs(args []string) []string {
	flags := make([]string, 0, len(args))
	positional := make([]string, 0, 1)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}
		flags = append(flags, arg)
		name := strings.TrimLeft(arg, "-")
		if index := strings.Index(name, "="); index >= 0 {
			name = name[:index]
		}
		if valueFlags[name] && !strings.Contains(arg, "=") && i+1 < len(args) {
			flags = append(flags, args[i+1])
			i++
		}
	}
	return append(flags, positional...)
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

func renderHuman(command string, payload any) string {
	var b strings.Builder
	switch v := payload.(type) {
	case explorer.Page:
		fmt.Fprintf(&b, "total=%d offset=%d returned=%d next_offset=%d\n", v.Total, v.Offset, v.Returned, v.NextOffset)
		for _, item := range v.Items {
			b.WriteString(formatMemory(item))
		}
	case explorer.MemoryView:
		if command == "show" || command == "get" {
			fmt.Fprintf(&b, "id: %s\ntype: %s\nstatus: %s\nscope: %s:%s\n", v.ID, v.Type, v.Status, v.Scope.Type, v.Scope.ID)
			fmt.Fprintf(&b, "importance: %.2f confidence: %.2f\n", v.Importance, v.Confidence)
			fmt.Fprintf(&b, "source_refs: %s\n", strings.Join(v.SourceRefs, ", "))
			fmt.Fprintf(&b, "created: %s updated: %s\n", v.CreatedAt, v.UpdatedAt)
			b.WriteString("content:\n")
			b.WriteString(v.Content)
			b.WriteString("\n")
		} else {
			b.WriteString(formatMemory(v))
		}
	case []explorer.MemoryView:
		for _, item := range v {
			b.WriteString(formatMemory(item))
		}
	}
	return b.String()
}

func formatMemory(m explorer.MemoryView) string {
	content := m.Content
	if m.ContentTruncated {
		content += "…"
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s:%s\t%s\n", m.ID, m.Type, m.Status, m.Scope.Type, m.Scope.ID, content)
}
