package application_test

import (
	"context"
	"testing"
	"time"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func TestRetrievalAsOfFiltersByValidityWindow(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-temporal"}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	from := now.Add(-48 * time.Hour)
	until := now.Add(-24 * time.Hour)

	old := domain.Memory{ID: "temp-old", Type: "fact", Content: "temporalmarker old fact", Scope: scope, Importance: 0.7, Confidence: 0.9, Status: domain.MemoryActive, ValidFrom: &from, ValidUntil: &until}
	currentFrom := until.Add(time.Hour)
	current := domain.Memory{ID: "temp-current", Type: "fact", Content: "temporalmarker current fact", Scope: scope, Importance: 0.7, Confidence: 0.9, Status: domain.MemoryActive, ValidFrom: &currentFrom}
	if err := store.CreateMemory(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, current); err != nil {
		t.Fatal(err)
	}

	svc := application.NewRetrievalService(store)
	// No asOf: both visible (legacy non-temporal path unchanged).
	all, err := svc.Search(ctx, application.RetrievalInput{Query: "temporalmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != 2 {
		t.Fatalf("without AsOf got %d items, want 2", len(all.Items))
	}

	// At the window: only the old fact is valid.
	atWindow := now.Add(-36 * time.Hour)
	got, err := svc.Search(ctx, application.RetrievalInput{Query: "temporalmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, AsOf: &atWindow})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Memory.ID != "temp-old" {
		t.Fatalf("at window got %v", got.Items)
	}

	// Now: the old fact is expired; the open-ended current fact stays.
	got2, err := svc.Search(ctx, application.RetrievalInput{Query: "temporalmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, AsOf: &now})
	if err != nil {
		t.Fatal(err)
	}
	if len(got2.Items) != 1 || got2.Items[0].Memory.ID != "temp-current" {
		t.Fatalf("at now got %v", got2.Items)
	}

	// Before the window: old not yet valid, current still valid (open-ended).
	before := now.Add(-72 * time.Hour)
	got3, err := svc.Search(ctx, application.RetrievalInput{Query: "temporalmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, AsOf: &before})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range got3.Items {
		if item.Memory.ID == "temp-old" {
			t.Fatal("not-yet-valid fact returned")
		}
	}
}

func TestSearchTracedRecordsValidityFilterReason(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-temporal-trace"}
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	until := from.Add(24 * time.Hour)
	expired := domain.Memory{ID: "temp-trace-expired", Type: "fact", Content: "temptrace expired fact", Scope: scope, Importance: 0.7, Confidence: 0.9, Status: domain.MemoryActive, ValidFrom: &from, ValidUntil: &until}
	live := domain.Memory{ID: "temp-trace-live", Type: "fact", Content: "temptrace live fact", Scope: scope, Importance: 0.7, Confidence: 0.9, Status: domain.MemoryActive}
	if err := store.CreateMemory(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, live); err != nil {
		t.Fatal(err)
	}
	svc := application.NewRetrievalService(store)
	now := until.Add(48 * time.Hour)
	_, trace, err := svc.SearchTraced(ctx, application.RetrievalInput{Query: "temptrace", VisibleScopes: []domain.Scope{scope}, TopK: 10, AsOf: &now})
	if err != nil {
		t.Fatal(err)
	}
	if trace.FilterReasons["validity"] < 1 {
		t.Fatalf("want validity filter reason, got %+v", trace.FilterReasons)
	}
	for _, id := range trace.SelectedIDs {
		if id == "temp-trace-expired" {
			t.Fatal("expired fact selected")
		}
	}
}
