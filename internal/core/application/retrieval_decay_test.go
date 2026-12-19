package application_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func TestRecencyDecayRanksRecentMemoryHigherButKeepsBothVisible(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "decay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "p"}
	now := time.Now().UTC()
	old := domain.Memory{ID: "decay-old", Type: "fact", Content: "decaymarker older fact", Scope: scope, Importance: .9, Confidence: .9, Status: domain.MemoryActive, CreatedAt: now.Add(-30 * 24 * time.Hour), UpdatedAt: now.Add(-30 * 24 * time.Hour)}
	recent := domain.Memory{ID: "decay-recent", Type: "fact", Content: "decaymarker newer fact", Scope: scope, Importance: .5, Confidence: .9, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateMemory(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, recent); err != nil {
		t.Fatal(err)
	}
	svc := application.NewRetrievalService(store)

	// No decay: higher importance wins even though it is older.
	plain, err := svc.Search(ctx, application.RetrievalInput{Query: "decaymarker", VisibleScopes: []domain.Scope{scope}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Items) != 2 || plain.Items[0].Memory.ID != "decay-old" {
		t.Fatalf("no-decay order = %v", idsOf(plain.Items))
	}

	// Strong decay: recency outweighs the importance gap, but both remain visible (no expiry).
	decayed, err := svc.Search(ctx, application.RetrievalInput{Query: "decaymarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, RecencyHalfLifeDays: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(decayed.Items) != 2 {
		t.Fatalf("decay must not drop old memories, got %v", idsOf(decayed.Items))
	}
	if decayed.Items[0].Memory.ID != "decay-recent" {
		t.Fatalf("decay order = %v, want recent first", idsOf(decayed.Items))
	}

	// AsOf at the old timestamp: recency computed relative to AsOf, so old fact is not penalized.
	atOld := now.Add(-30 * 24 * time.Hour)
	asOf, err := svc.Search(ctx, application.RetrievalInput{Query: "decaymarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, RecencyHalfLifeDays: 3, AsOf: &atOld})
	if err != nil {
		t.Fatal(err)
	}
	if asOf.Items[0].Memory.ID != "decay-old" {
		t.Fatalf("AsOf decay order = %v", idsOf(asOf.Items))
	}
}
