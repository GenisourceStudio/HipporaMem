package coreruntime

import (
	"context"
	"path/filepath"
	"testing"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func TestOpenWithVectorOptionAddsSemanticRoute(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "core.db")
	rt, err := OpenWithOptions(ctx, db, Options{Vector: VectorOptions{Provider: "lexvec"}})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if _, err := rt.CreateMemory(ctx, coreapp.CreateMemoryInput{
		Type: "fact", Content: "vector option marker alpha", Scope: domain.Scope{Type: domain.ScopePersonal},
		Importance: 0.5, Confidence: 1, IdempotencyKey: "vect-1",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := rt.Recall(ctx, coreapp.RetrievalInput{Query: "vector option marker", VisibleScopes: []domain.Scope{{Type: domain.ScopePersonal}}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) == 0 {
		t.Fatal("vector route returned no items")
	}
}
