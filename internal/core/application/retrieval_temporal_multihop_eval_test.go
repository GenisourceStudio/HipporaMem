package application_test

import (
	"context"
	"testing"
	"time"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// The dedicated RET-008 evaluation fixture: a small synthetic scenario that
// exercises valid-time filtering (AsOf) and multi-hop graph expansion, on the
// real Core RetrievalService + sqlitecore store.
//
// Temporal scenario
//
//	fact "database chosen" valid [2026-01-01, 2026-04-01)
//	fact "database changed" valid [2026-04-01, ...)
//	→ AsOf=2026-02-01 must return only the first; AsOf=2026-05-01 only the second.
//
// Multi-hop scenario
//
//	anchor --related_to--> middle --supports--> leaf
//	query "anchor only" hits anchor textually; only MaxGraphDepth=2 reaches leaf.
func TestDedicatedTemporalAndMultiHopEvaluation(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-ret008-eval"}
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	apr := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	first := domain.Memory{ID: "ret008-db-first", Type: "decision", Content: "ret008marker database was SQLite before April", Scope: scope,
		Importance: 0.8, Confidence: 0.9, Status: domain.MemoryActive, ValidFrom: &jan, ValidUntil: &apr}
	second := domain.Memory{ID: "ret008-db-second", Type: "decision", Content: "ret008marker database changed to PostgreSQL in April", Scope: scope,
		Importance: 0.8, Confidence: 0.9, Status: domain.MemoryActive, ValidFrom: &apr}
	if err := store.CreateMemory(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, second); err != nil {
		t.Fatal(err)
	}

	anchor := seedCoreMemory(t, store, "ret008-anchor", "ret008anchor the special project anchor", scope, domain.MemoryActive)
	middle := seedCoreMemory(t, store, "ret008-middle", "unrelated wording hop one", scope, domain.MemoryActive)
	leaf := seedCoreMemory(t, store, "ret008-leaf", "unrelated wording hop two compensation", scope, domain.MemoryActive)
	for _, rel := range []domain.MemoryRelation{
		{ID: "ret008-r1", From: anchor.ID, To: middle.ID, Type: domain.RelationRelatedTo, Weight: 0.9},
		{ID: "ret008-r2", From: middle.ID, To: leaf.ID, Type: domain.RelationSupports, Weight: 0.8},
	} {
		if err := store.CreateRelation(ctx, rel); err != nil {
			t.Fatal(err)
		}
	}

	svc := application.NewRetrievalService(store)

	// --- temporal evaluation: the correct answer depends on AsOf ---
	feb := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	may := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	febRes, err := svc.Search(ctx, application.RetrievalInput{Query: "ret008marker database", VisibleScopes: []domain.Scope{scope}, TopK: 10, AsOf: &feb})
	if err != nil {
		t.Fatal(err)
	}
	if febIDs := idsOf(febRes.Items); len(febIDs) != 1 || febIDs[0] != "ret008-db-first" {
		t.Fatalf("temporal AsOf=Feb expected only first fact, got %v", febIDs)
	}
	mayRes, err := svc.Search(ctx, application.RetrievalInput{Query: "ret008marker database", VisibleScopes: []domain.Scope{scope}, TopK: 10, AsOf: &may})
	if err != nil {
		t.Fatal(err)
	}
	if mayIDs := idsOf(mayRes.Items); len(mayIDs) != 1 || mayIDs[0] != "ret008-db-second" {
		t.Fatalf("temporal AsOf=May expected only second fact, got %v", mayIDs)
	}
	if noAsOf, err := svc.Search(ctx, application.RetrievalInput{Query: "ret008marker database", VisibleScopes: []domain.Scope{scope}, TopK: 10}); err != nil {
		t.Fatal(err)
	} else if len(noAsOf.Items) != 2 {
		t.Fatalf("without AsOf wanting both facts, got %v", idsOf(noAsOf.Items))
	}

	// --- multi-hop evaluation: depth 1 must not see leaf; depth 2 must ---
	d1, err := svc.Search(ctx, application.RetrievalInput{Query: "ret008anchor", VisibleScopes: []domain.Scope{scope}, TopK: 10, MaxGraphDepth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if containsID(d1.Items, "ret008-leaf") {
		t.Fatalf("depth 1 reached 2-hop leaf: %v", idsOf(d1.Items))
	}
	if !containsID(d1.Items, "ret008-middle") {
		t.Fatalf("depth 1 missed 1-hop middle: %v", idsOf(d1.Items))
	}
	d2, err := svc.Search(ctx, application.RetrievalInput{Query: "ret008anchor", VisibleScopes: []domain.Scope{scope}, TopK: 10, MaxGraphDepth: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !containsID(d2.Items, "ret008-leaf") {
		t.Fatalf("depth 2 missed 2-hop leaf: %v", idsOf(d2.Items))
	}
}

func idsOf(items []application.RetrievalItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, string(it.Memory.ID))
	}
	return out
}

func containsID(items []application.RetrievalItem, id string) bool {
	for _, it := range items {
		if string(it.Memory.ID) == id {
			return true
		}
	}
	return false
}
