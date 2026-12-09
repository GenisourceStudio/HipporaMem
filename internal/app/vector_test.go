package app

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
)

func TestVectorIndexerRebuildsFromCanonicalMemories(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	memory := &domain.Memory{
		ID:                domain.ID("rebuild-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "The user prefers concise technical explanations.",
		NormalizedContent: "the user prefers concise technical explanations.",
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	deleted := *memory
	deleted.ID = domain.ID("deleted-rebuild-memory")
	deleted.Status = domain.StatusDeleted
	if err := store.Memories().Create(ctx, &deleted); err != nil {
		t.Fatalf("create deleted memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	index := lexvec.NewIndex()
	indexer := NewVectorIndexer(embedder, index)

	count, err := indexer.Rebuild(ctx, store)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if count != 1 {
		t.Fatalf("indexed count = %d, want 1", count)
	}

	query, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed query: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search vector index: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("vector hits = %+v, want only %s", hits, memory.ID)
	}
}


// TestVectorIndexerRebuildRefreshesExistingPersistentVectors verifies that a
// stale persisted vector is replaced from canonical memory content. This can
// happen when a best-effort write after a memory update previously failed.
func TestVectorIndexerRebuildRefreshesExistingPersistentVectors(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	memory := &domain.Memory{
		ID:                domain.ID("rebuild-refresh-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "obsolete zebra preference phrase",
		NormalizedContent: "obsolete zebra preference phrase",
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create persistent index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)

	oldVector, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed old content: %v", err)
	}
	if err := index.Put(ctx, memory.ID, oldVector); err != nil {
		t.Fatalf("store old vector: %v", err)
	}

	memory.Content = "replacement xylophone preference phrase"
	memory.NormalizedContent = "replacement xylophone preference phrase"
	if err := store.Memories().Update(ctx, memory); err != nil {
		t.Fatalf("update canonical memory: %v", err)
	}

	count, err := indexer.Rebuild(ctx, store)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if count != 1 {
		t.Fatalf("refreshed count = %d, want 1", count)
	}

	query, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed updated content: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search refreshed index: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("vector hits = %+v, want refreshed memory %s", hits, memory.ID)
	}
}
