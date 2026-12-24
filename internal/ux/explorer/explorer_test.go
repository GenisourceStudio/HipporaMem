package explorer

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

func testStore(t *testing.T) (context.Context, *sqlitecore.Store, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "core.db")
	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	memories := []domain.Memory{
		{ID: "m-1", Type: "fact", Content: "alpha project convention " + strings.Repeat("long body ", 30),
			Scope: domain.Scope{Type: domain.ScopeProject, ID: "p1"}, Importance: .5, Confidence: .9,
			Status: domain.MemoryActive, Tags: []string{"convention"}, Entities: []string{"Alice"}, SourceRef: "agent://src/1", CreatedAt: now, UpdatedAt: now},
		{ID: "m-2", Type: "decision", Content: "beta personal note",
			Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .3, Confidence: .8,
			Status: domain.MemoryActive, Tags: []string{"note"}, CreatedAt: now, UpdatedAt: now},
		{ID: "m-3", Type: "fact", Content: "alpha archived record",
			Scope: domain.Scope{Type: domain.ScopeProject, ID: "p1"}, Importance: .2, Confidence: .7,
			Status: domain.MemoryArchived, CreatedAt: now, UpdatedAt: now},
	}
	for _, m := range memories {
		if err := store.CreateMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreateRelation(ctx, domain.MemoryRelation{
		ID: "r-1", From: "m-1", To: "m-3", Type: domain.RelationSupersedes, Weight: .8, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := sqlitecore.OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	return ctx, ro, dbPath
}

func fileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestBrowsePagingFiltersAndBoundedContent(t *testing.T) {
	ctx, store, dbPath := testStore(t)
	before := fileHash(t, dbPath)

	page, err := Browse(ctx, store, Filter{Limit: 2, Offset: 0, ContentChars: DefaultContentChars})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || page.Returned != 2 || page.NextOffset != 2 {
		t.Fatalf("paging = total %d returned %d next %d", page.Total, page.Returned, page.NextOffset)
	}
	if !page.Items[0].ContentTruncated {
		t.Fatal("long content should be truncated by default")
	}
	if len(page.Items[0].Content) > DefaultContentChars {
		t.Fatal("content exceeded default bound")
	}
	if page.Relations != 1 || len(page.RelationSamples) != 1 {
		t.Fatalf("relation summary = %d/%d", page.Relations, len(page.RelationSamples))
	}
	if len(page.Entities) != 1 || page.Entities[0] != "Alice" {
		t.Fatalf("entities = %v", page.Entities)
	}
	if len(page.Scopes) != 2 {
		t.Fatalf("scopes = %v", page.Scopes)
	}

	filtered, err := Browse(ctx, store, Filter{ScopeType: "project", ScopeID: "p1", Tag: "convention", ContentChars: 0})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 1 || filtered.Items[0].ID != "m-1" || filtered.Items[0].Content != "" {
		t.Fatalf("filtered page = %+v", filtered)
	}

	if got := fileHash(t, dbPath); got != before {
		t.Fatal("browse mutated the Core database file")
	}
}

func TestGetAndSearchAreReadOnly(t *testing.T) {
	ctx, store, dbPath := testStore(t)
	before := fileHash(t, dbPath)

	got, err := Get(ctx, store, "m-1", -1)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentTruncated || !strings.Contains(got.Content, "long body") {
		t.Fatalf("get did not return full content: %+v", got)
	}
	if len(got.SourceRefs) != 1 || got.SourceRefs[0] != "agent://src/1" {
		t.Fatalf("source refs = %v", got.SourceRefs)
	}

	scopes, err := AllScopes(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	results, err := Search(ctx, store, "alpha", scopes, 10, 40, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("search results = %d, want 2", len(results))
	}
	if _, err := Search(ctx, store, "alpha", nil, 10, 40, false); err == nil {
		t.Fatal("search without scopes must fail")
	}
	if got := fileHash(t, dbPath); got != before {
		t.Fatal("get/search mutated the Core database file")
	}
}

func TestParseScope(t *testing.T) {
	cases := []struct {
		in   string
		want domain.Scope
		ok   bool
	}{
		{"personal", domain.Scope{Type: domain.ScopePersonal}, true},
		{"project:p1", domain.Scope{Type: domain.ScopeProject, ID: "p1"}, true},
		{"agent_private:a1", domain.Scope{Type: domain.ScopeAgentPrivate, ID: "a1"}, true},
		{"project", domain.Scope{}, false},
		{"unknown:x", domain.Scope{}, false},
	}
	for _, tc := range cases {
		got, err := ParseScope(tc.in)
		if (err == nil) != tc.ok {
			t.Errorf("ParseScope(%q) error = %v", tc.in, err)
			continue
		}
		if tc.ok && got != tc.want {
			t.Errorf("ParseScope(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}
