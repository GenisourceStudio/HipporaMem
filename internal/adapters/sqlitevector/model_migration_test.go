package sqlitevector

import (
	"context"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"

	"hippora/internal/core/domain"
)

func TestListAndDeleteModelNamespace(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "vectors.db")
	core, err := sqlitecore.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ix, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	base := time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		m := domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: id, Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: base, UpdatedAt: base}
		if err := core.CreateMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
		for _, model := range []string{"model-old", "model-new"} {
			if _, err := ix.PutIfCurrent(ctx, m, model, []byte("payload")); err != nil {
				t.Fatal(err)
			}
		}
	}
	models, err := ix.ListModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(models)
	if len(models) != 2 || models[0] != "model-new" || models[1] != "model-old" {
		t.Fatalf("models = %v", models)
	}

	removed, err := ix.DeleteModel(ctx, "model-old")
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	models, _ = ix.ListModels(ctx)
	if len(models) != 1 || models[0] != "model-new" {
		t.Fatalf("models after delete = %v", models)
	}
	if _, err := ix.DeleteModel(ctx, ""); err == nil {
		t.Fatal("empty model must fail")
	}
}
