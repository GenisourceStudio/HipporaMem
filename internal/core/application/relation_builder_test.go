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

func TestRelationBuilderCreatesDeterministicEdges(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "rb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	scope := domain.Scope{Type: domain.ScopePersonal}
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	mk := func(id string, content string, entities []string, age time.Duration, srcRecord string) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: content, Scope: scope,
			Importance: .5, Confidence: .8, Status: domain.MemoryActive,
			Entities: entities, SourceRecordID: srcRecord,
			CreatedAt: base.Add(age), UpdatedAt: base.Add(age)}
	}
	if err := store.CreateMemory(ctx, mk("m1", "alpha uses SQLite storage", []string{"SQLite"}, 0, "raw-1")); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, mk("m2", "beta also uses SQLite", []string{"SQLite"}, time.Hour, "")); err != nil {
		t.Fatal(err)
	}

	cfg := application.DefaultRelationBuilderConfig()
	cfg.Enabled = true // disable semantic (no embedder passed anyway)
	b := application.NewRelationBuilder(store, nil, cfg).WithFacetSearch(store).WithSourceRecordLookup(store)
	// m2 is a sibling sharing raw-1 conceptually; create m1b with same source record to test derived_from
	if err := store.CreateMemory(ctx, mk("m1b", "alpha's SQLite decision detail", []string{}, 2*time.Minute, "raw-1")); err != nil {
		t.Fatal(err)
	}
	rels, err := b.BuildFor(ctx, mk("m1b", "alpha's SQLite decision detail", []string{}, 2*time.Minute, "raw-1"))
	if err != nil {
		t.Fatal(err)
	}
	// should include derived_from m1 (same source record)
	foundDerived := false
	for _, r := range rels {
		if r.Type == domain.RelationDerivedFrom && (r.From == "m1b" && r.To == "m1" || r.From == "m1" && r.To == "m1b") {
			foundDerived = true
		}
	}
	if !foundDerived {
		t.Fatalf("expected derived_from edge via source record; got %+v", rels)
	}

	// entity co-occurrence: BuildFor for m1b should have related_to to m1 and m2 via SQLite? m1b has no entities.
	// Now build for m2 (has SQLite entity) and expect related_to to m1.
	rels2, err := b.BuildFor(ctx, mk("m2", "beta also uses SQLite", []string{"SQLite"}, time.Hour, ""))
	if err != nil {
		t.Fatal(err)
	}
	foundEntity := false
	for _, r := range rels2 {
		if r.Type == domain.RelationEntity {
			foundEntity = true
		}
	}
	if !foundEntity {
		t.Fatalf("expected entity edge via entity co-occurrence; got %+v", rels2)
	}

	// Verify duplicates are not auto-generated as a relation type.
	for _, r := range append(rels, rels2...) {
		if r.Type == domain.RelationDuplicates {
			t.Fatalf("builder must never create duplicates edge: %+v", r)
		}
	}

	// idempotent: running again should not error or duplicate.
	if _, err := b.BuildFor(ctx, mk("m2", "beta also uses SQLite", []string{"SQLite"}, time.Hour, "")); err != nil {
		t.Fatalf("second BuildFor should be idempotent: %v", err)
	}
	rsFrom, err := store.ListRelationsFrom(ctx, "m2", 20)
	if err != nil {
		t.Fatal(err)
	}
	rsTo, err := store.ListRelationsTo(ctx, "m2", 20)
	if err != nil {
		t.Fatal(err)
	}
	rs := append(rsFrom, rsTo...)
	n := 0
	for _, r := range rs {
		if r.Type == domain.RelationEntity || r.Type == domain.RelationTemporal {
			n++
		}
	}
	if n == 0 {
		t.Fatal("expected entity/temporal relations in store")
	}
}

// TestMemoryServiceCreateBuildsAutoEdges is the regression test for the
// write-time edge builder hook: Create with a RelationBuilder attached must
// persist at least one automatic edge when a sibling shares an entity.
func TestMemoryServiceCreateBuildsAutoEdges(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "rb-create.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	scope := domain.Scope{Type: domain.ScopePersonal}
	rb := application.NewRelationBuilder(store, nil, application.DefaultRelationBuilderConfig()).
		WithFacetSearch(store).WithSourceRecordLookup(store)
	svc := application.NewMemoryService(store, nil).WithRelationBuilder(rb)
	r1, err := svc.Create(ctx, application.CreateMemoryInput{Type: "fact", Content: "the project uses SQLite for storage", Scope: scope, Importance: .5, Confidence: .8, Entities: []string{"SQLite"}, IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.Create(ctx, application.CreateMemoryInput{Type: "fact", Content: "the project uses SQLite for storage layer", Scope: scope, Importance: .5, Confidence: .8, Entities: []string{"SQLite"}, IdempotencyKey: "k2"})
	if err != nil {
		t.Fatal(err)
	}
	fr, _ := store.ListRelationsFrom(ctx, r2.Memory.ID, 20)
	to, _ := store.ListRelationsTo(ctx, r2.Memory.ID, 20)
	if len(fr)+len(to) == 0 {
		t.Fatalf("Create with RelationBuilder attached produced no edges (r1=%s r2=%s)", r1.Memory.ID, r2.Memory.ID)
	}
}

// TestRelationBuilderTemporalType: temporal adjacency edges now use the
// Mnemon-style `temporal` type (not related_to).
func TestRelationBuilderTemporalType(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "rb-temporal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	scope := domain.Scope{Type: domain.ScopePersonal}
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	mk := func(id string, age time.Duration) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: "temporal fact " + id, Scope: scope,
			Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: base.Add(age), UpdatedAt: base.Add(age)}
	}
	if err := store.CreateMemory(ctx, mk("t1", 0)); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMemory(ctx, mk("t2", time.Hour)); err != nil {
		t.Fatal(err)
	}
	cfg := application.DefaultRelationBuilderConfig()
	b := application.NewRelationBuilder(store, nil, cfg).WithFacetSearch(store).WithSourceRecordLookup(store)
	rels, err := b.BuildFor(ctx, mk("t2", time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rels {
		if r.Type == domain.RelationTemporal {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a temporal edge; got %+v", rels)
	}
}
