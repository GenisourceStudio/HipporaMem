package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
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
	m := domain.Memory{ID: "insp-1", Type: "fact", Content: "alpha inspector marker",
		Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .5, Confidence: .8,
		Status: domain.MemoryActive, Tags: []string{"audit"}, SourceRef: "agent://src/insp",
		CreatedAt: now, UpdatedAt: now}
	if err := s.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestInspectorListJSONAndHuman(t *testing.T) {
	db := testDB(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"list", "-db", db, "-json"}, &out); err != nil {
		t.Fatal(err)
	}
	var page explorer.Page
	if err := json.Unmarshal(out.Bytes(), &page); err != nil {
		t.Fatalf("invalid JSON: %s", out.String())
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "insp-1" {
		t.Fatalf("page = %+v", page)
	}
	if len(page.Items[0].Content) > explorer.DefaultContentChars {
		t.Fatal("list content was not bounded")
	}

	out.Reset()
	if err := run(context.Background(), []string{"list", "-db", db}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "insp-1") || !strings.Contains(out.String(), "total=1") {
		t.Fatalf("human output = %s", out.String())
	}
}

func TestInspectorShowAndSearch(t *testing.T) {
	db := testDB(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"show", "-db", db, "insp-1", "-full"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "alpha inspector marker") || !strings.Contains(out.String(), "agent://src/insp") {
		t.Fatalf("show output = %s", out.String())
	}

	out.Reset()
	if err := run(context.Background(), []string{"search", "-db", db, "alpha", "-json"}, &out); err != nil {
		t.Fatal(err)
	}
	var items []explorer.MemoryView
	if err := json.Unmarshal(out.Bytes(), &items); err != nil {
		t.Fatalf("invalid JSON: %s", out.String())
	}
	if len(items) != 1 || items[0].ID != "insp-1" {
		t.Fatalf("search items = %+v", items)
	}
}

func TestInspectorRejectsMutatingCommandsAndMissingDB(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"edit", "-db", "x", "insp-1"},
		{"rm", "-db", "x", "insp-1"},
		{"list"},
	} {
		if err := run(context.Background(), args, &bytes.Buffer{}); !ux.IsUsage(err) {
			t.Errorf("args %v: want usage error, got %v", args, err)
		}
	}
}
