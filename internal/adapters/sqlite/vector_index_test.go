package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/domain"
)

func TestVectorIndexIsSharedAcrossStoreInstances(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "shared", "hippora.db")

	storeA, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store A: %v", err)
	}
	defer storeA.Close()

	storeB, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store B: %v", err)
	}
	defer storeB.Close()

	memory := &domain.Memory{
		ID:                domain.ID("shared-vector-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "The user prefers concise technical explanations.",
		NormalizedContent: "the user prefers concise technical explanations.",
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := storeA.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	indexA, err := NewVectorIndex(storeA.DB(), embedder)
	if err != nil {
		t.Fatalf("create index A: %v", err)
	}
	indexB, err := NewVectorIndex(storeB.DB(), embedder)
	if err != nil {
		t.Fatalf("create index B: %v", err)
	}

	vector, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if err := indexA.Put(ctx, memory.ID, vector); err != nil {
		t.Fatalf("put vector from process A: %v", err)
	}

	exists, err := indexB.(interface {
		Has(context.Context, domain.ID) (bool, error)
	}).Has(ctx, memory.ID)
	if err != nil {
		t.Fatalf("check vector from process B: %v", err)
	}
	if !exists {
		t.Fatal("process B cannot see vector written by process A")
	}

	hits, err := indexB.Search(ctx, vector, 10, 0.15)
	if err != nil {
		t.Fatalf("search from process B: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("process B hits = %+v, want memory %s", hits, memory.ID)
	}

	if err := indexB.Delete(ctx, memory.ID); err != nil {
		t.Fatalf("delete vector from process B: %v", err)
	}
	hits, err = indexA.Search(ctx, vector, 10, 0.15)
	if err != nil {
		t.Fatalf("search after delete from process A: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("process A still sees deleted vector: %+v", hits)
	}
}
