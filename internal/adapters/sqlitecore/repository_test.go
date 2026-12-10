package sqlitecore

import (
	"context"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func TestMemoryFTSStaysConsistentWithCreateUpdateAndDelete(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	m := memory("memory-fts", "nebula project uses SQLite")
	if err := store.CreateMemory(ctx, m); err != nil { t.Fatal(err) }
	assertFTSHits(t, store, "nebula", 1)

	m.Content = "quartz project uses PostgreSQL"
	if err := store.UpdateMemory(ctx, m); err != nil { t.Fatal(err) }
	assertFTSHits(t, store, "nebula", 0)
	assertFTSHits(t, store, "quartz", 1)

	m.Status = domain.MemoryDeleted
	if err := store.UpdateMemory(ctx, m); err != nil { t.Fatal(err) }
	assertFTSHits(t, store, "quartz", 0)
	stored, err := store.GetMemory(ctx, m.ID)
	if err != nil { t.Fatal(err) }
	if stored.DeletedAt == nil { t.Fatal("soft-deleted memory must have deleted_at") }
}

func assertFTSHits(t *testing.T, store *Store, term string, expected int) {
	t.Helper()
	var count int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM memory_fts WHERE memory_fts MATCH ?", term).Scan(&count); err != nil {
		t.Fatalf("query FTS for %q: %v", term, err)
	}
	if count != expected { t.Fatalf("FTS hits for %q = %d, want %d", term, count, expected) }
}

func TestRelationRepositoryEnforcesEndpointsAndListsBothDirections(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if err := store.CreateMemory(ctx, memory("source", "source")); err != nil { t.Fatal(err) }
	if err := store.CreateMemory(ctx, memory("target", "target")); err != nil { t.Fatal(err) }

	rel := domain.MemoryRelation{ID:"relation-1", From:"source", To:"target", Type:domain.RelationSupports, Weight:0.95}
	if err := store.CreateRelation(ctx, rel); err != nil { t.Fatal(err) }
	outgoing, err := store.ListRelationsFrom(ctx, "source", 10)
	if err != nil { t.Fatal(err) }
	incoming, err := store.ListRelationsTo(ctx, "target", 10)
	if err != nil { t.Fatal(err) }
	if len(outgoing) != 1 || outgoing[0].ID != rel.ID { t.Fatalf("unexpected outgoing relations: %+v", outgoing) }
	if len(incoming) != 1 || incoming[0].ID != rel.ID { t.Fatalf("unexpected incoming relations: %+v", incoming) }

	err = store.CreateRelation(ctx, domain.MemoryRelation{
		ID:"invalid-relation", From:"source", To:"missing", Type:domain.RelationRelatedTo, Weight:0.5,
	})
	if err == nil { t.Fatal("relation with a missing endpoint must fail foreign-key validation") }
	if _, err := store.GetMemory(ctx, "missing"); err == nil || !isNotFound(err) {
		if err == nil { t.Fatal("missing memory unexpectedly exists") }
	}
}

func isNotFound(err error) bool { return err != nil && (err == ports.ErrNotFound || contains(err.Error(), ports.ErrNotFound.Error())) }
