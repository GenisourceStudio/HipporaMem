package retrievaldebug

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func TestTraceIsContentFree(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "core.db")
	store, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	content := "traceonlymarker BODY_SECRET_NEVER_PRINT"
	m := domain.Memory{ID: "dbg-1", Type: "fact", Content: content,
		Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .6, Confidence: .9,
		Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := sqlitecore.OpenReadOnly(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()

	query := "traceonlymarker"
	trace, err := Trace(ctx, ro, Options{Query: query, Scopes: []domain.Scope{{Type: domain.ScopePersonal}}, TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if trace.QueryHash != coreapp.HashQuery(query) {
		t.Fatalf("query_hash = %q", trace.QueryHash)
	}
	if len(trace.RouteNames) == 0 || trace.RouteCandidates["fts5"] == 0 {
		t.Fatalf("trace routes = %+v", trace.RouteNames)
	}
	if len(trace.SelectedIDs) != 1 || trace.SelectedIDs[0] != "dbg-1" {
		t.Fatalf("selected = %v", trace.SelectedIDs)
	}
	payload, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), query) || strings.Contains(string(payload), "BODY_SECRET_NEVER_PRINT") {
		t.Fatalf("trace leaked content: %s", payload)
	}
	if err := EnsureContentFree(payload, query, "BODY_SECRET_NEVER_PRINT"); err != nil {
		t.Fatal(err)
	}
	if err := EnsureContentFree(payload, "dbg-1"); err == nil {
		t.Fatal("expected leak detection")
	}
}

func TestTraceRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	if _, err := Trace(ctx, nil, Options{Query: "q", Scopes: []domain.Scope{{Type: domain.ScopePersonal}}}); err == nil {
		t.Fatal("nil store must fail")
	}
	db := filepath.Join(t.TempDir(), "core.db")
	s, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	ro, err := sqlitecore.OpenReadOnly(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err := Trace(ctx, ro, Options{Scopes: []domain.Scope{{Type: domain.ScopePersonal}}}); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := Trace(ctx, ro, Options{Query: "q"}); err == nil {
		t.Fatal("empty scopes must fail")
	}
}
