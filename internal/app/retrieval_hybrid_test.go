package app

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/domain"
)

func TestHybridRetrievalVectorRoute(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// Seed memories that are semantically related but use different wording,
	// so the vector route can recall them even when keyword FTS would not.
	seedMemory(t, store, domain.ID("m-sqlite"), "agent-1", "proj-1", "semantic", "project_fact", "Hippora Desktop 版本初期使用 SQLite 作为数据库")
	seedMemory(t, store, domain.ID("m-ui"), "agent-1", "proj-1", "semantic", "user_preference", "用户偏好极简紧凑的界面设计")

	embedder := lexvec.NewEmbedder()
	index := lexvec.NewIndex()
	indexer := NewVectorIndexer(embedder, index)

	// Index the seeded memories.
	for _, id := range []domain.ID{"m-sqlite", "m-ui"} {
		m, _ := store.Memories().Get(ctx, id)
		_ = indexer.IndexMemory(ctx, m)
	}

	retrieval := NewRetrievalService(store, embedder, index)

	// Query that shares lexical features (bigrams/tokens) with the DB memory
	// but is phrased differently, exercising the vector route.
	out, err := retrieval.Search(ctx, SearchInput{
		Query: "数据库 存储方案 SQLite",
		Scope: Scope{AgentID: "agent-1", ProjectID: "proj-1"},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	// The vector route should surface m-sqlite (DB-related).
	found := false
	for _, item := range out.Bundle.Items {
		if item.MemoryID == "m-sqlite" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected vector route to recall m-sqlite; got items=%v", out.Bundle.Items)
	}

	// The retrieval routes meta should include "vector" (hybrid enabled).
	hasVector := false
	for _, r := range out.Bundle.Meta.RetrievalRoutes {
		if r == "vector" {
			hasVector = true
		}
	}
	if !hasVector {
		t.Errorf("expected vector route in meta, got %v", out.Bundle.Meta.RetrievalRoutes)
	}
}

func TestRRFFusionMergesRoutes(t *testing.T) {
	a := domain.SearchResult{Memory: &domain.Memory{ID: "m1"}, RelevanceScore: 1.0, MatchedRoutes: []string{"keyword"}}
	b := domain.SearchResult{Memory: &domain.Memory{ID: "m1"}, RelevanceScore: 1.0, MatchedRoutes: []string{"vector"}}
	c := domain.SearchResult{Memory: &domain.Memory{ID: "m2"}, RelevanceScore: 1.0, MatchedRoutes: []string{"keyword"}}

	fused := rrfFuse([]domain.SearchResult{a, c}, []domain.SearchResult{b})
	if len(fused) != 2 {
		t.Fatalf("fused length = %d, want 2", len(fused))
	}
	// m1 recalled by both routes should rank first and carry both route tags.
	if fused[0].Memory.ID != "m1" {
		t.Errorf("top fused = %s, want m1", fused[0].Memory.ID)
	}
	if len(fused[0].MatchedRoutes) != 2 {
		t.Errorf("m1 routes = %v, want [keyword vector]", fused[0].MatchedRoutes)
	}
}
