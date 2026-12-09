package app

import (
	"context"
	"testing"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

func seedMemory(t *testing.T, store storage.Store, id domain.ID, agent, project, ct, cc, content string) {
	t.Helper()
	m := &domain.Memory{
		ID:                id,
		AgentID:           agent,
		ProjectID:         project,
		CognitiveType:     domain.CognitiveType(ct),
		ContentCategory:   domain.ContentCategory(cc),
		Content:           content,
		NormalizedContent: content,
		Confidence:        0.9,
		Importance:        0.8,
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(context.Background(), m); err != nil {
		t.Fatalf("seed memory: %v", err)
	}
}

func TestRetrievalKeywordSearch(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m1"), "agent-1", "proj-1", "semantic", "project_fact", "Hippora Desktop 版本初期使用 SQLite 作为数据库")
	seedMemory(t, store, domain.ID("m2"), "agent-1", "proj-1", "semantic", "constraint", "记忆模块必须按项目作用域隔离")
	seedMemory(t, store, domain.ID("m3"), "agent-1", "proj-2", "semantic", "project_fact", "另一个项目使用 PostgreSQL")

	svc := NewRetrievalService(store, nil, nil)

	// Keyword search for "SQLite" should hit m1.
	out, err := svc.Search(ctx, SearchInput{
		Query: "SQLite",
		Scope: Scope{AgentID: "agent-1", ProjectID: "proj-1"},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(out.Bundle.Items) == 0 {
		t.Fatalf("expected results for SQLite, got none")
	}
	if out.Bundle.Items[0].MemoryID != "m1" {
		t.Errorf("top result = %q, want m1", out.Bundle.Items[0].MemoryID)
	}

	// Scope isolation: searching within proj-1 must not return m3 (proj-2).
	for _, item := range out.Bundle.Items {
		if item.MemoryID == "m3" {
			t.Errorf("scope isolation violated: m3 leaked into proj-1 results")
		}
	}
}

func TestRetrievalChineseBigram(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m1"), "agent-1", "proj-1", "semantic", "constraint", "记忆模块必须做作用域隔离")

	svc := NewRetrievalService(store, nil, nil)

	// 2-char Chinese query must be handled by the bigram fallback.
	out, err := svc.Search(ctx, SearchInput{
		Query: "隔离",
		Scope: Scope{AgentID: "agent-1", ProjectID: "proj-1"},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(out.Bundle.Items) == 0 {
		t.Fatalf("expected bigram match for '隔离', got none")
	}
}

func TestRetrievalDeletedExcluded(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m1"), "agent-1", "proj-1", "semantic", "project_fact", "临时记忆内容需要删除")
	if err := store.Memories().Delete(ctx, domain.ID("m1")); err != nil {
		t.Fatalf("delete: %v", err)
	}

	svc := NewRetrievalService(store, nil, nil)
	out, err := svc.Search(ctx, SearchInput{
		Query: "临时记忆",
		Scope: Scope{AgentID: "agent-1", ProjectID: "proj-1"},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, item := range out.Bundle.Items {
		if item.MemoryID == "m1" {
			t.Errorf("deleted memory m1 returned in search results")
		}
	}
}

func TestTokenBudgetTruncation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		id := domain.ID(string(rune('a'+i)) + "-mem")
		seedMemory(t, store, id, "agent-1", "proj-1", "semantic", "project_fact",
			"这是一个包含较多文字的记忆内容，用于测试 token 预算截断逻辑是否正确工作。")
	}

	svc := NewRetrievalService(store, nil, nil)
	out, err := svc.Search(ctx, SearchInput{
		Query:       "记忆内容",
		Scope:       Scope{AgentID: "agent-1", ProjectID: "proj-1"},
		TokenBudget: 10, // very small budget forces truncation
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !out.Bundle.Meta.Truncated {
		t.Errorf("expected truncation with tiny budget, got truncated=false")
	}
	if out.Bundle.Meta.EstimatedTokens > out.Bundle.Meta.TokenBudget {
		t.Errorf("estimated tokens %d exceeds budget %d", out.Bundle.Meta.EstimatedTokens, out.Bundle.Meta.TokenBudget)
	}
}


func TestCrossAgentVisibilityScopes(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seeds := []*domain.Memory{
		{ID: "global-a", ScopeType: domain.ScopePersonal, AgentID: "agent-a", Content: "cross-agent global preference", NormalizedContent: "cross-agent global preference", Status: domain.StatusActive, CognitiveType: "semantic", ContentCategory: "user_preference"},
		{ID: "project-a", ScopeType: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-1", Content: "cross-agent project decision", NormalizedContent: "cross-agent project decision", Status: domain.StatusActive, CognitiveType: "semantic", ContentCategory: "project_fact"},
		{ID: "private-a", ScopeType: domain.ScopeAgentPrivate, AgentID: "agent-a", Content: "cross-agent private note alpha", NormalizedContent: "cross-agent private note alpha", Status: domain.StatusActive, CognitiveType: "semantic", ContentCategory: "note"},
		{ID: "private-b", ScopeType: domain.ScopeAgentPrivate, AgentID: "agent-b", Content: "cross-agent private note beta", NormalizedContent: "cross-agent private note beta", Status: domain.StatusActive, CognitiveType: "semantic", ContentCategory: "note"},
		{ID: "project-other", ScopeType: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-2", Content: "cross-agent unrelated project", NormalizedContent: "cross-agent unrelated project", Status: domain.StatusActive, CognitiveType: "semantic", ContentCategory: "project_fact"},
	}
	for _, m := range seeds {
		if err := store.Memories().Create(ctx, m); err != nil {
			t.Fatalf("seed %s: %v", m.ID, err)
		}
	}

	svc := NewRetrievalService(store, nil, nil)
	out, err := svc.Search(ctx, SearchInput{
		Query: "cross-agent",
		Scope: Scope{AgentID: "agent-b", ProjectID: "project-1"},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	got := map[string]bool{}
	for _, item := range out.Bundle.Items {
		got[item.MemoryID] = true
	}
	for _, want := range []string{"global-a", "project-a", "private-b"} {
		if !got[want] {
			t.Errorf("Agent B should retrieve %s; got %v", want, got)
		}
	}
	for _, hidden := range []string{"private-a", "project-other"} {
		if got[hidden] {
			t.Errorf("Agent B must not retrieve %s; got %v", hidden, got)
		}
	}
}



// retrievalTestVector is a deterministic vector used to isolate retrieval
// filtering behavior from embedding model behavior.
type retrievalTestVector struct{}

func (retrievalTestVector) Similarity(storage.Vector) float64 { return 1 }

type retrievalTestEmbedder struct{}

func (retrievalTestEmbedder) Embed(context.Context, string) (storage.Vector, error) {
	return retrievalTestVector{}, nil
}
func (retrievalTestEmbedder) ID() string { return "retrieval-test" }

type retrievalTestIndex struct {
	hits           []storage.VectorHit
	requestedLimit int
}

func (ix *retrievalTestIndex) Put(context.Context, domain.ID, storage.Vector) error { return nil }
func (ix *retrievalTestIndex) Delete(context.Context, domain.ID) error { return nil }
func (ix *retrievalTestIndex) Close() error { return nil }
func (ix *retrievalTestIndex) Search(_ context.Context, _ storage.Vector, limit int, _ float64) ([]storage.VectorHit, error) {
	ix.requestedLimit = limit
	hits := ix.hits
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func TestVectorRetrievalFiltersBeforeApplyingLimit(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, "foreign-1", "agent-x", "project-x", "semantic", "project_fact", "unrelated scope one")
	seedMemory(t, store, "foreign-2", "agent-y", "project-y", "semantic", "project_fact", "unrelated scope two")
	seedMemory(t, store, "visible", "agent-a", "project-a", "semantic", "project_fact", "visible memory")

	index := &retrievalTestIndex{hits: []storage.VectorHit{
		{MemoryID: "foreign-1", Similarity: 0.99},
		{MemoryID: "foreign-2", Similarity: 0.98},
		{MemoryID: "visible", Similarity: 0.97},
	}}
	svc := NewRetrievalService(store, retrievalTestEmbedder{}, index)

	out, err := svc.Search(ctx, SearchInput{
		Query: "query with no lexical match",
		Scope: Scope{AgentID: "agent-a", ProjectID: "project-a"},
		TopK:  1,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if index.requestedLimit != 0 {
		t.Fatalf("vector search limit = %d, want 0 (unbounded before filtering)", index.requestedLimit)
	}
	if len(out.Bundle.Items) != 1 || out.Bundle.Items[0].MemoryID != "visible" {
		t.Fatalf("visible result was crowded out by other scopes: %+v", out.Bundle.Items)
	}
}
