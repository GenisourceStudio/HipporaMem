package hybrid

import (
	"context"
	"testing"

	"hippora/internal/core/domain"
)

func TestLexicalRerankerPreservesSetAndAlphaZeroKeepsOrder(t *testing.T) {
	ctx := context.Background()
	r, err := NewLexicalReranker(0)
	if err != nil {
		t.Fatal(err)
	}
	cands := []domain.Memory{{ID: "c", Content: "unrelated"}, {ID: "a", Content: "灰度单笔上限"}, {ID: "b", Content: "other"}}
	got, err := r.Rerank(ctx, "灰度单笔上限", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != "c" || got[1] != "a" || got[2] != "b" {
		t.Fatalf("alpha=0 changed order: %v", got)
	}
}

func TestLexicalRerankerBoostsOverlap(t *testing.T) {
	ctx := context.Background()
	r, err := NewLexicalReranker(0.5)
	if err != nil {
		t.Fatal(err)
	}
	cands := []domain.Memory{
		{ID: "m1", Content: "random"},
		{ID: "z", Content: "unrelated content here"},
		{ID: "a", Content: "灰度单笔上限 500 美元"},
		{ID: "m4", Content: "random"},
		{ID: "m5", Content: "random"},
	}
	got, err := r.Rerank(ctx, "灰度单笔上限", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("reranker changed candidate set: %v", got)
	}
	pos := func(id domain.MemoryID) int {
		for i, v := range got {
			if v == id {
				return i
			}
		}
		return -1
	}
	if pos("a") >= pos("z") {
		t.Fatalf("lexical boost failed to promote overlapping candidate: %v", got)
	}
}

func TestLexicalRerankerRejectsBadInput(t *testing.T) {
	if _, err := NewLexicalReranker(1); err == nil {
		t.Fatal("bad alpha must fail")
	}
	r, _ := NewLexicalReranker(0.1)
	if _, err := r.Rerank(context.Background(), "q", []domain.Memory{{ID: "x"}, {ID: "x"}}); err == nil {
		t.Fatal("duplicate id must fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Rerank(ctx, "q", nil); err == nil {
		t.Fatal("canceled ctx must fail")
	}
}
