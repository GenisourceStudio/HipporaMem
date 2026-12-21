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
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/ux"
)

func testDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "core.db")
	store, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	m := domain.Memory{ID: "trace-cli-1", Type: "fact", Content: "debugmarker BODY_SECRET_CLI",
		Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .7, Confidence: .9,
		Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDebuggerOutputsTraceWithoutContent(t *testing.T) {
	db := testDB(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-db", db, "-query", "debugmarker", "-scopes", "personal"}, &out); err != nil {
		t.Fatal(err)
	}
	payload := out.String()
	if strings.Contains(payload, "debugmarker") || strings.Contains(payload, "BODY_SECRET_CLI") {
		t.Fatalf("debugger leaked content: %s", payload)
	}
	var trace coreapp.RetrievalTrace
	if err := json.Unmarshal(out.Bytes(), &trace); err != nil {
		t.Fatalf("invalid trace JSON: %s", payload)
	}
	if trace.QueryHash != coreapp.HashQuery("debugmarker") || trace.RouteCandidates["fts5"] == 0 {
		t.Fatalf("trace = %+v", trace)
	}
	if len(trace.SelectedIDs) != 1 || trace.SelectedIDs[0] != "trace-cli-1" {
		t.Fatalf("selected IDs = %v", trace.SelectedIDs)
	}
}

func TestDebuggerUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"-query", "x"},
		{"-db", "missing.db"},
		{"-db", "missing.db", "-query", "x", "-as-of", "not-a-time"},
	} {
		if err := run(context.Background(), args, &bytes.Buffer{}); !ux.IsUsage(err) {
			t.Errorf("args %v: want usage error, got %v", args, err)
		}
	}
}
