package vectorreranker_test

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/vectorreranker"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// integrationEmbedder gives deterministic vectors chosen so the matching
// content scores highest for its query.
type integrationEmbedder struct{}

func (integrationEmbedder) ID() string { return "integration-reranker-v1" }
func (integrationEmbedder) Embed(_ context.Context, text string) (ports.Vector, error) {
	v := make([]float64, 4)
	for i := 0; i < len(text) && i < 4; i++ {
		v[int(text[i])%4] += float64(int(text[i])%3 + 1)
	}
	return integrationVector(v), nil
}
func (integrationEmbedder) MarshalVector(v ports.Vector) ([]byte, error) {
	return []byte("ignored"), nil
}
func (integrationEmbedder) UnmarshalVector([]byte) (ports.Vector, error) {
	return integrationVector{1, 0, 0, 0}, nil
}

type integrationVector []float64

func (v integrationVector) Similarity(other ports.Vector) float64 {
	w, ok := other.(integrationVector)
	if !ok || len(w) != len(v) {
		return 0
	}
	dot, a, b := 0.0, 0.0, 0.0
	for i := range v {
		dot += v[i] * w[i]
		a += v[i] * v[i]
		b += w[i] * w[i]
	}
	if a == 0 || b == 0 {
		return 0
	}
	return dot / (a * b / 2) // deterministic order only; no need for a true cosine
}

func seedIntegrationMemory(t *testing.T, store *sqlitecore.Store, id, content string, scope domain.Scope) domain.Memory {
	t.Helper()
	m := domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: content, Scope: scope,
		Importance: 0.7, Confidence: 0.9, Status: domain.MemoryActive}
	if err := store.WithinTransaction(context.Background(), func(tx ports.Transaction) error {
		return tx.Memories().CreateMemory(context.Background(), m)
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCosineRerankerIntegratesWithCoreRetrievalService(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "rerank.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "project-reranker"}
	seedIntegrationMemory(t, store, "rerank-one", "rerankmarker alpha content", scope)
	seedIntegrationMemory(t, store, "rerank-two", "rerankmarker beta content", scope)

	emb := integrationEmbedder{}
	rr, err := vectorreranker.New(emb, vectorreranker.Options{})
	if err != nil {
		t.Fatal(err)
	}
	service, err := coreapp.NewRetrievalServiceWithRoutesAndReranker(store, nil, rr)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.Search(ctx, coreapp.RetrievalInput{
		Query: "rerankmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("want 2 items, got %d", len(got.Items))
	}
	seen := map[domain.MemoryID]bool{}
	for _, it := range got.Items {
		if seen[it.Memory.ID] {
			t.Fatalf("duplicate ID in retrieval result: %s", it.Memory.ID)
		}
		seen[it.Memory.ID] = true
		if len(it.MatchedRoutes) == 0 {
			t.Fatalf("rerank lost route provenance for %s", it.Memory.ID)
		}
	}
}
