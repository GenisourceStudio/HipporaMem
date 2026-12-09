package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/domain"
	"hippora/internal/storage"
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


// dimensionTestVector and dimensionTestCodec provide a small vector
// implementation for exercising dimension validation in the SQLite adapter.
type dimensionTestVector []float64

func (v dimensionTestVector) Dimension() int { return len(v) }

func (v dimensionTestVector) Similarity(other storage.Vector) float64 {
	o, ok := other.(dimensionTestVector)
	if !ok || len(v) != len(o) {
		return 0
	}
	return 1
}

type dimensionTestCodec struct{}

func (dimensionTestCodec) MarshalVector(vector storage.Vector) ([]byte, error) {
	value, ok := vector.(dimensionTestVector)
	if !ok {
		return nil, fmt.Errorf("unexpected vector type %T", vector)
	}
	return json.Marshal(value)
}

func (dimensionTestCodec) UnmarshalVector(data []byte) (storage.Vector, error) {
	var value dimensionTestVector
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func TestVectorIndexRejectsStoredDimensionMismatch(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "dimension.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	index := &vectorIndex{db: store.DB(), modelID: "dimension-test-v1", codec: dimensionTestCodec{}}
	if err := index.Put(ctx, domain.ID("dimension-memory"), dimensionTestVector{1, 0, 0}); err != nil {
		t.Fatalf("put stored vector: %v", err)
	}

	if _, err := index.Search(ctx, dimensionTestVector{1, 0}, 10, 0); err == nil {
		t.Fatal("search should reject vectors with incompatible dimensions")
	} else if !strings.Contains(err.Error(), "vector dimension mismatch") {
		t.Fatalf("search error = %v, want dimension mismatch", err)
	}

	hits, err := index.Search(ctx, dimensionTestVector{1, 0, 0}, 10, 0)
	if err != nil {
		t.Fatalf("search with matching dimension: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != domain.ID("dimension-memory") {
		t.Fatalf("matching-dimension hits = %+v, want dimension-memory", hits)
	}
}
