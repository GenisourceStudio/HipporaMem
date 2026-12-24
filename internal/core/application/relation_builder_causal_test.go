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

func TestRelationBuilderCausalKeywordDirection(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "rb-causal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	scope := domain.Scope{Type: domain.ScopePersonal}
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	mk := func(id, content string, age time.Duration) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: content, Scope: scope,
			Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: base.Add(age), UpdatedAt: base.Add(age)}
	}
	// cause: "team lacks Redis experience"; effect: "chose SQLite because ..."
	if err := store.CreateMemory(ctx, mk("cause-1", "The team has no Redis experience and the budget is tight", 0)); err != nil {
		t.Fatal(err)
	}
	effect := mk("effect-1", "We chose SQLite as the storage because the team lacks Redis experience", time.Hour)
	if err := store.CreateMemory(ctx, effect); err != nil {
		t.Fatal(err)
	}
	b := application.NewRelationBuilder(store, nil, application.DefaultRelationBuilderConfig()).WithFacetSearch(store)
	rels, err := b.BuildFor(ctx, effect)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rels {
		if r.Type == domain.RelationCausal {
			found = true
			if r.From != "cause-1" || r.To != "effect-1" {
				t.Fatalf("causal direction wrong: %s -> %s", r.From, r.To)
			}
		}
	}
	if !found {
		t.Fatalf("expected a causal edge; got %+v", rels)
	}
}

func TestRelationBuilderNarrativeSameSessionSequence(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "rb-nar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	scope := domain.Scope{Type: domain.ScopePersonal}
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	mk := func(id, content string, at time.Time) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: content, Scope: scope,
			Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: base, UpdatedAt: base,
			Metadata: map[string]string{"source_session_id": "sess-1", "source_occurred_at": at.Format(time.RFC3339Nano)}}
	}
	earlier := mk("nar-1", "we discussed the plan", base)
	later := mk("nar-2", "then we implemented the plan", base.Add(time.Hour))
	if err := store.CreateMemory(ctx, earlier); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, later); err != nil {
		t.Fatal(err)
	}
	b := application.NewRelationBuilder(store, nil, application.DefaultRelationBuilderConfig()).WithFacetSearch(store)
	rels, err := b.BuildFor(ctx, later)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rels {
		if r.Type == domain.RelationNarrative {
			found = true
			if r.From != "nar-1" || r.To != "nar-2" {
				t.Fatalf("narrative direction wrong: %s -> %s", r.From, r.To)
			}
		}
	}
	if !found {
		t.Fatalf("expected narrative edge; got %+v", rels)
	}
}
