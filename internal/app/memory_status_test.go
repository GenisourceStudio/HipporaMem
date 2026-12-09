package app

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
)

func TestUpdateRejectsInvalidStatus(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	svc := NewMemoryService(store, UUID, nil)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	bogus := domain.LifecycleStatus("not-a-status")
	if _, err := svc.Update(ctx, m.ID, UpdateInput{Status: &bogus}); err == nil {
		t.Error("expected error for invalid status")
	}
}

func TestUpdateRejectsIllegalTransition(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	svc := NewMemoryService(store, UUID, nil)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// active -> superseded is not a direct user transition in our policy
	// (supersede happens via the resolver, not the update path). Use a clearly
	// illegal transition: move to rejected is only from rejected.
	rejected := domain.StatusRejected
	if _, err := svc.Update(ctx, m.ID, UpdateInput{Status: &rejected}); err == nil {
		t.Error("expected error for illegal transition active -> rejected")
	}
}

func TestUpdateAllowsArchived(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	svc := NewMemoryService(store, UUID, nil)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	archived := domain.StatusArchived
	updated, err := svc.Update(ctx, m.ID, UpdateInput{Status: &archived})
	if err != nil {
		t.Fatalf("update to archived: %v", err)
	}
	if updated.Status != domain.StatusArchived {
		t.Errorf("status = %q, want archived", updated.Status)
	}
}


func TestUpdateToDeletedDeindexesVector(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	embedder := lexvec.NewEmbedder()
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create vector index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)
	svc := NewMemoryService(store, UUID, indexer)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "agent-a"},
		CognitiveType:   "semantic",
		ContentCategory: "user_preference",
		Content:         "status deletion should remove its vector",
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}

	query, err := embedder.Embed(ctx, m.Content)
	if err != nil {
		t.Fatalf("embed query: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search before deletion: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != m.ID {
		t.Fatalf("hits before deletion = %+v, want memory %s", hits, m.ID)
	}

	deleted := domain.StatusDeleted
	updated, err := svc.Update(ctx, m.ID, UpdateInput{Status: &deleted})
	if err != nil {
		t.Fatalf("update memory to deleted: %v", err)
	}
	if updated.Status != domain.StatusDeleted {
		t.Fatalf("updated status = %q, want deleted", updated.Status)
	}

	hits, err = index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search after deletion: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("deleted memory vector remains indexed: %+v", hits)
	}
}


func TestUpdateToRejectedDeindexesVector(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	embedder := lexvec.NewEmbedder()
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create vector index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)
	memory := &domain.Memory{
		ID:                domain.ID("rejected-vector-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "rejected memories must not retain vectors",
		NormalizedContent: "rejected memories must not retain vectors",
		Status:            domain.StatusCandidate,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create candidate memory: %v", err)
	}
	if err := indexer.IndexMemory(ctx, memory); err != nil {
		t.Fatalf("index candidate memory: %v", err)
	}

	query, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed query: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search before rejection: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("hits before rejection = %+v, want memory %s", hits, memory.ID)
	}

	rejected := domain.StatusRejected
	svc := NewMemoryService(store, UUID, indexer)
	updated, err := svc.Update(ctx, memory.ID, UpdateInput{Status: &rejected})
	if err != nil {
		t.Fatalf("update memory to rejected: %v", err)
	}
	if updated.Status != domain.StatusRejected {
		t.Fatalf("updated status = %q, want rejected", updated.Status)
	}

	hits, err = index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search after rejection: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("rejected memory vector remains indexed: %+v", hits)
	}

	if _, err := indexer.Rebuild(ctx, store); err != nil {
		t.Fatalf("rebuild after rejection: %v", err)
	}
	hits, err = index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search after rebuild: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("rebuild re-indexed rejected memory: %+v", hits)
	}
}
