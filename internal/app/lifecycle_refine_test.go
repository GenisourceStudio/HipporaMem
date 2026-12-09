package app

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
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


func TestResolverRefineRefreshesPersistentVector(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	oldContent := "obsolete banana preference"
	newContent := "replacement xylophone preference"
	existing := &domain.Memory{
		ID:                domain.ID("refine-vector-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           oldContent,
		NormalizedContent: oldContent,
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, existing); err != nil {
		t.Fatalf("create existing memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create persistent vector index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)
	if err := indexer.IndexMemory(ctx, existing); err != nil {
		t.Fatalf("index original memory: %v", err)
	}

	resolver := NewResolver(store, nil, nil)
	resolver.SetIndexer(indexer)
	candidate := &domain.Candidate{
		Content:         newContent,
		CognitiveType:   existing.CognitiveType,
		ContentCategory: existing.ContentCategory,
		Confidence:      0.9,
		Importance:      0.8,
	}
	event := &domain.Event{
		ID: "refine-vector-event", ScopeType: domain.ScopePersonal,
		AgentID: "agent-a", SourceRef: "session/refine",
	}
	if err := resolver.ApplyResolution(ctx, event, candidate, Resolution{
		Kind: domain.ResolutionRefine, Existing: existing,
	}); err != nil {
		t.Fatalf("apply refinement: %v", err)
	}

	newQuery, err := embedder.Embed(ctx, newContent)
	if err != nil {
		t.Fatalf("embed new content: %v", err)
	}
	newHits, err := index.Search(ctx, newQuery, 10, 0.15)
	if err != nil {
		t.Fatalf("search new content: %v", err)
	}
	if len(newHits) != 1 || newHits[0].MemoryID != existing.ID {
		t.Fatalf("new-content vector hits = %+v, want refined memory %s", newHits, existing.ID)
	}

	oldQuery, err := embedder.Embed(ctx, oldContent)
	if err != nil {
		t.Fatalf("embed old content: %v", err)
	}
	oldHits, err := index.Search(ctx, oldQuery, 10, 0.15)
	if err != nil {
		t.Fatalf("search old content: %v", err)
	}
	if len(oldHits) != 0 {
		t.Fatalf("obsolete vector is still searchable after refinement: %+v", oldHits)
	}
}
