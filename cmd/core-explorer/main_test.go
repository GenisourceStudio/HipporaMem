package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/ux"
	"hippora/internal/ux/explorer"
)

func testDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "core.db")
	s, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i, content := range []string{"first explorer entry", "second explorer entry"} {
		m := domain.Memory{ID: domain.MemoryID("exp-" + string(rune('1'+i))), Type: "fact", Content: content,
			Scope: domain.Scope{Type: domain.ScopeProject, ID: "p1"}, Importance: .5, Confidence: .8,
			Status: domain.MemoryActive, Tags: []string{"explore"}, CreatedAt: now, UpdatedAt: now}
		if err := s.CreateMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestExplorerOutputsBoundedPagedJSON(t *testing.T) {
	db := testDB(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-db", db, "-n", "1"}, &out); err != nil {
		t.Fatal(err)
	}
	var page explorer.Page
	if err := json.Unmarshal(out.Bytes(), &page); err != nil {
		t.Fatalf("invalid JSON: %s", out.String())
	}
	if page.Total != 2 || page.Returned != 1 || page.NextOffset != 1 {
		t.Fatalf("page = %+v", page)
	}
	if len(page.Items[0].Content) > explorer.DefaultContentChars {
		t.Fatal("content exceeded bound")
	}
	if len(page.Scopes) != 1 || page.Scopes[0].ID != "p1" {
		t.Fatalf("scopes = %+v", page.Scopes)
	}
}

func TestExplorerFiltersAndFullContent(t *testing.T) {
	db := testDB(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-db", db, "-tag", "explore", "-content-chars", "0"}, &out); err != nil {
		t.Fatal(err)
	}
	var page explorer.Page
	if err := json.Unmarshal(out.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || page.Items[0].Content != "" {
		t.Fatalf("filtered page = %+v", page)
	}
	out.Reset()
	if err := run(context.Background(), []string{"-db", db, "-full"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Items[0].ContentTruncated {
		t.Fatal("-full should keep full content")
	}
}

func TestExplorerRequiresDB(t *testing.T) {
	if err := run(context.Background(), nil, &bytes.Buffer{}); !ux.IsUsage(err) {
		t.Fatalf("want usage error, got %v", err)
	}
}
