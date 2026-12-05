package app

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

func TestResolverReinforcementIsNoOp(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m-exist"), "a", "p", "semantic", "project_fact", "项目使用 SQLite 数据库")

	model := &fakeModel{compareKind: domain.ResolutionReinforcement}
	resolver := NewResolver(store, model, nil)

	cand := &domain.Candidate{
		Content:         "再次确认项目使用 SQLite 数据库",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.9,
		Importance:      0.8,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Kind != domain.ResolutionReinforcement {
		t.Fatalf("kind = %q, want reinforcement", res.Kind)
	}

	// Reinforcement is a no-op: no new memory is created.
	evt := &domain.Event{ID: "evt-r", AgentID: "a", ProjectID: "p", SourceRef: "s/1"}
	if err := resolver.ApplyResolution(ctx, evt, cand, res); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// Memory count should still be 1 (no duplicate created).
	all, _ := store.Memories().List(ctx, domain.SearchFilter{AgentID: "a", ProjectID: "p"}, nil, 100)
	if len(all) != 1 {
		t.Errorf("memory count = %d, want 1 (reinforcement should not create new memory)", len(all))
	}
}

func TestResolverRefine(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m-exist"), "a", "p", "semantic", "project_fact", "项目使用 SQLite 数据库")

	model := &fakeModel{compareKind: domain.ResolutionRefine}
	resolver := NewResolver(store, model, nil)

	cand := &domain.Candidate{
		Content:         "项目使用 SQLite 数据库（WAL 模式）",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.9,
		Importance:      0.8,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Kind != domain.ResolutionRefine {
		t.Fatalf("kind = %q, want refine", res.Kind)
	}

	// Refine should UPDATE the existing memory (new version), not create a
	// duplicate.
	evt := &domain.Event{ID: "evt-ref", AgentID: "a", ProjectID: "p", SourceRef: "s/1"}
	if err := resolver.ApplyResolution(ctx, evt, cand, res); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// The existing memory's content should be refined, version bumped.
	got, err := store.Memories().Get(ctx, domain.ID("m-exist"))
	if err != nil {
		t.Fatalf("get existing: %v", err)
	}
	if got.Content != cand.Content {
		t.Errorf("content = %q, want refined %q", got.Content, cand.Content)
	}
	if got.CurrentVersion != 2 {
		t.Errorf("version = %d, want 2", got.CurrentVersion)
	}

	// No new memory created (still 1 memory).
	all, _ := store.Memories().List(ctx, domain.SearchFilter{AgentID: "a", ProjectID: "p"}, nil, 100)
	if len(all) != 1 {
		t.Errorf("memory count = %d, want 1 (refine updates, not creates)", len(all))
	}
}
