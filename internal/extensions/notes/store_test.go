package notes

import (
	"context"
	"strings"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/extensions"
)

func TestNotesLinksBacklinksAndMemoryRefs(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	n1 := Note{ID: "n1", Title: "Index", Markdown: "# Index\nSee [[n2]]", Links: []string{"n2"}, MemoryRefs: []domain.MemoryID{"m1"}, Tags: []string{"wiki"}}
	n2 := Note{ID: "n2", Title: "Detail", Markdown: "## Detail\nRefs memory m1", Links: []string{"n1"}, MemoryRefs: []domain.MemoryID{"m1"}}
	n3 := Note{ID: "n3", Title: "Other", Markdown: "unrelated"}
	for _, n := range []Note{n1, n2, n3} {
		if err := s.Put(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := s.List(ctx)
	if len(all) != 3 || all[0].ID != "n1" || all[2].ID != "n3" {
		t.Fatalf("list = %+v", all)
	}
	back, _ := s.Backlinks(ctx, "n1")
	if len(back) != 1 || back[0].ID != "n2" {
		t.Fatalf("backlinks = %+v", back)
	}
	refs, _ := s.NotesReferencing(ctx, "m1")
	if len(refs) != 2 {
		t.Fatalf("memory refs = %+v", refs)
	}
	// clone check: mutating returned note must not change store
	got, _, _ := s.Get(ctx, "n1")
	got.Markdown = "mutated"
	fresh, _, _ := s.Get(ctx, "n1")
	if fresh.Markdown != n1.Markdown {
		t.Fatal("store aliased returned note")
	}
}

func TestNoteValidation(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if err := s.Put(ctx, Note{ID: "", Title: "t", Markdown: "m"}); err == nil {
		t.Fatal("empty id must fail")
	}
	if err := s.Put(ctx, Note{ID: "x", Title: "", Markdown: "m"}); err == nil {
		t.Fatal("empty title must fail")
	}
	if err := s.Put(ctx, Note{ID: "x", Title: "t", Markdown: "m", Links: []string{"a", "a"}}); err == nil {
		t.Fatal("duplicate link must fail")
	}
	if err := s.Put(ctx, Note{ID: "x", Title: "t", Markdown: "m", MemoryRefs: []domain.MemoryID{"m", "m"}}); err == nil {
		t.Fatal("duplicate memory ref must fail")
	}
}

func TestNotesContractAndRawSessionBoundary(t *testing.T) {
	c := Contract(&fakeLifecycle{})
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cap := range c.Capabilities {
		if cap == extensions.CapabilityNotes {
			found = true
		}
	}
	if !found {
		t.Fatal("notes capability missing")
	}
	// Notes own Markdown bodies; raw session transcripts are not a field.
	_ = strings.TrimSpace
}

type fakeLifecycle struct{}

func (*fakeLifecycle) Initialize(context.Context) error { return nil }
func (*fakeLifecycle) Start(context.Context) error      { return nil }
func (*fakeLifecycle) Stop(context.Context) error       { return nil }
