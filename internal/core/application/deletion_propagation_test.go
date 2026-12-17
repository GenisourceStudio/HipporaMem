package application_test

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// MEM-009: deleting a Memory must propagate to its relations so no graph edge
// points at (or from) a forgotten Memory.
func TestDeleteMemoryPropagatesToRelations(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "deletion-relations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ms := application.NewMemoryService(store, nil)
	mk := func(content, key string) domain.MemoryID {
		r, err := ms.Create(ctx, application.CreateMemoryInput{Type: "fact", Content: content, Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .5, Confidence: .8, IdempotencyKey: key})
		if err != nil {
			t.Fatal(err)
		}
		return r.Memory.ID
	}
	a := mk("alpha deletion", "del-rel-a")
	b := mk("beta deletion", "del-rel-b")
	c := mk("gamma deletion", "del-rel-c")
	rs := application.NewRelationService(store, nil)
	for _, rel := range []application.CreateRelationInput{
		{From: a, To: b, Type: domain.RelationRelatedTo, Weight: .5, IdempotencyKey: "del-rel-1"},
		{From: c, To: b, Type: domain.RelationRelatedTo, Weight: .5, IdempotencyKey: "del-rel-2"},
	} {
		if _, err := rs.Create(ctx, rel); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ms.Delete(ctx, a, "del-rel-delete-a"); err != nil {
		t.Fatal(err)
	}

	out, err := store.ListRelationsFrom(ctx, a, 10)
	if err != nil {
		t.Fatal(err)
	}
	in, err := store.ListRelationsTo(ctx, a, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(out)+len(in) != 0 {
		t.Fatalf("relations still point at deleted memory: from=%+v to=%+v", out, in)
	}

	// Relations not touching the deleted Memory must survive.
	bOut, err := store.ListRelationsFrom(ctx, b, 10)
	if err != nil {
		t.Fatal(err)
	}
	bIn, err := store.ListRelationsTo(ctx, b, 10)
	if err != nil {
		t.Fatal(err)
	}
	remaining := len(bOut) + len(bIn)
	if remaining != 1 {
		t.Fatalf("unrelated relation should survive, got %d: %+v %+v", remaining, bOut, bIn)
	}
}
