package unified

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/extensions/notes"
)

func TestUnifiedRecallMergesMemoryAndLinkedNotes(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := domain.Memory{ID: "m1", Type: "fact", Content: "unifiedmarker core memory", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"},
		Importance: .7, Confidence: .9, Status: domain.MemoryActive, SourceRef: "agent://s#1",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := store.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	svc := application.NewRetrievalService(store)

	ns := notes.NewStore()
	if err := ns.Put(ctx, notes.Note{ID: "n1", Title: "Linked note", Markdown: "# Linked\nunifiedmarker commentary", MemoryRefs: []domain.MemoryID{"m1"}, Links: nil}); err != nil {
		t.Fatal(err)
	}
	if err := ns.Put(ctx, notes.Note{ID: "n2", Title: "Unlinked", Markdown: "no reference", MemoryRefs: nil}); err != nil {
		t.Fatal(err)
	}

	r, err := New(svc, ns)
	if err != nil {
		t.Fatal(err)
	}
	items, err := r.Recall(ctx, application.RetrievalInput{Query: "unifiedmarker", VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v, want memory+linked note", items)
	}
	kinds := map[Kind]bool{}
	for _, it := range items {
		kinds[it.Kind] = true
		if it.Kind == KindMemory && (it.Source != "agent://s#1" || it.Memory == nil || it.Note != nil) {
			t.Fatalf("memory item = %+v", it)
		}
		if it.Kind == KindNote && (it.Source != "note://n1" || it.Note == nil || it.Memory != nil) {
			t.Fatalf("note item = %+v", it)
		}
	}
	if !kinds[KindMemory] || !kinds[KindNote] {
		t.Fatalf("kinds = %v", kinds)
	}
	// raw evidence must rank ahead of linked note
	if items[0].Kind != KindMemory {
		t.Fatalf("first item = %s/%s", items[0].Kind, items[0].ID)
	}
}

func TestUnifiedValidation(t *testing.T) {
	if _, err := New(nil, notes.NewStore()); err == nil {
		t.Fatal("nil searcher must fail")
	}
	if _, err := New(application.NewRetrievalService(nil), nil); err == nil {
		t.Fatal("nil notes store must fail")
	}
}
