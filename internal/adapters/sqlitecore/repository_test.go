package sqlitecore

import (
	"context"
	"errors"
	"testing"
	"time"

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
	if _, err := store.GetMemory(ctx, "missing"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("missing memory error = %v, want ErrNotFound", err)
	}
}


func TestListMemoriesForVectorIndexUsesStableIDPagesAndExcludesDeleted(t *testing.T) {
	store:=openTestStore(t)
	ctx:=context.Background()
	items:=[]domain.Memory{
		memory("page-a","active one"),
		memory("page-b","active two"),
		memory("page-c","active three"),
		memory("page-d","active four"),
		memory("page-e","deleted five"),
	}
	items[1].Status=domain.MemoryArchived
	items[3].Status=domain.MemoryArchived
	items[4].Status=domain.MemoryDeleted
	now:=time.Now().UTC()
	items[4].DeletedAt=&now
	for _,item:=range items {
		if err:=store.CreateMemory(ctx,item);err!=nil { t.Fatalf("create %s: %v",item.ID,err) }
	}

	first,err:=store.ListMemoriesForVectorIndex(ctx,"",2)
	if err!=nil { t.Fatal(err) }
	if len(first)!=2 || first[0].ID!="page-a" || first[1].ID!="page-b" {
		t.Fatalf("first vector index page = %+v",first)
	}
	second,err:=store.ListMemoriesForVectorIndex(ctx,first[1].ID,2)
	if err!=nil { t.Fatal(err) }
	if len(second)!=2 || second[0].ID!="page-c" || second[1].ID!="page-d" {
		t.Fatalf("second vector index page = %+v",second)
	}
	third,err:=store.ListMemoriesForVectorIndex(ctx,second[1].ID,2)
	if err!=nil { t.Fatal(err) }
	if len(third)!=0 { t.Fatalf("deleted Memory must not be backfilled: %+v",third) }
}


func TestRelationRepositoryCanonicalizesSymmetricEdgesButPreservesDirectedEdges(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"a-node", "z-node"} {
		if err := store.CreateMemory(ctx, memory(id, id)); err != nil { t.Fatal(err) }
	}
	if err := store.CreateRelation(ctx, domain.MemoryRelation{
		ID: "symmetric-edge", From: "z-node", To: "a-node",
		Type: domain.RelationRelatedTo, Weight: .5,
	}); err != nil { t.Fatal(err) }
	symmetric, err := store.GetRelation(ctx, "symmetric-edge")
	if err != nil { t.Fatal(err) }
	if symmetric.From != "a-node" || symmetric.To != "z-node" {
		t.Fatalf("symmetric relation endpoints = %s -> %s", symmetric.From, symmetric.To)
	}
	if err := store.CreateRelation(ctx, domain.MemoryRelation{
		ID: "directed-edge", From: "z-node", To: "a-node",
		Type: domain.RelationSupports, Weight: .8,
	}); err != nil { t.Fatal(err) }
	directed, err := store.GetRelation(ctx, "directed-edge")
	if err != nil { t.Fatal(err) }
	if directed.From != "z-node" || directed.To != "a-node" {
		t.Fatalf("directed relation endpoints changed: %s -> %s", directed.From, directed.To)
	}
}
