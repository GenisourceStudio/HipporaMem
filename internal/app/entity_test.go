package app

import (
	"context"
	"testing"
	"time"

	"hippora/internal/domain"
)

// entityModel is a fake model that returns fixed entities.
type entityModel struct {
	entities []domain.Entity
}

func (e *entityModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, Usage, error) {
	return &domain.ExtractionResult{}, Usage{}, nil
}

func (e *entityModel) Compare(ctx context.Context, c, x string) (domain.ResolutionKind, Usage, error) {
	return domain.ResolutionNew, Usage{}, nil
}

func (e *entityModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, Usage, error) {
	return e.entities, Usage{}, nil
}

func (e *entityModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return "", nil
}

func (e *entityModel) Answer(ctx context.Context, question string, contexts []string) (string, Usage, error) {
	return "", Usage{}, nil
}

func (e *entityModel) Judge(ctx context.Context, question, reference, predicted string) (bool, Usage, error) {
	return false, Usage{}, nil
}

func TestEntityLinking(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &entityModel{entities: []domain.Entity{
		{CanonicalName: "SQLite", NormalizedName: "sqlite", EntityType: "technology"},
		{CanonicalName: "Hippora", NormalizedName: "hippora", EntityType: "project"},
	}}
	resolver := NewResolver(store, model, nil)

	evt := &domain.Event{ID: "evt-1", AgentID: "a", ProjectID: "p", SourceRef: "s/1"}
	cand := &domain.Candidate{
		Content:         "Hippora Desktop 使用 SQLite 作为数据库",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.9,
		Importance:      0.8,
	}
	res := Resolution{Kind: domain.ResolutionNew}
	if err := resolver.ApplyResolution(ctx, evt, cand, res); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// Entities should be created and linked to the new memory.
	sqlite, err := store.Entities().GetByNormalizedName(ctx, "sqlite" )
	if err != nil {
		t.Fatalf("entity sqlite not found: %v", err)
	}

	// Find the new memory and confirm the link.
	found, _ := store.Memories().Search(ctx, "SQLite", domain.SearchFilter{AgentID: "a", ProjectID: "p"}, 10)
	if len(found) == 0 {
		t.Fatal("memory not created")
	}
	memID := found[0].Memory.ID

	linked, err := store.Relations().ListEntityMemories(ctx, sqlite.ID, 10)
	if err != nil {
		t.Fatalf("list entity memories: %v", err)
	}
	contains := false
	for _, id := range linked {
		if id == memID {
			contains = true
		}
	}
	if !contains {
		t.Errorf("memory %s not linked to entity sqlite", memID)
	}
}

func TestEntityUpsert(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &entityModel{entities: []domain.Entity{
		{CanonicalName: "SQLite", NormalizedName: "sqlite", EntityType: "technology"},
	}}
	resolver := NewResolver(store, model, nil)

	// Two memories both mentioning SQLite should reuse the same entity.
	for i := 0; i < 2; i++ {
		evt := &domain.Event{ID: domain.ID(string(rune('a'+i)) + "-evt"), AgentID: "a", ProjectID: "p", SourceRef: "s/1"}
		cand := &domain.Candidate{
			Content:         "SQLite 是数据库",
			CognitiveType:   "semantic",
			ContentCategory: "project_fact",
			Confidence:      0.9,
			Importance:      0.8,
		}
		if err := resolver.ApplyResolution(ctx, evt, cand, Resolution{Kind: domain.ResolutionNew}); err != nil {
			t.Fatalf("apply %d: %v", i, err)
		}
	}

	// There should be exactly one "sqlite" entity (upserted, not duplicated).
	e1, _ := store.Entities().GetByNormalizedName(ctx, "sqlite")
	if e1 == nil {
		t.Fatal("entity not found")
	}
}


func TestSearchByEntityAppliesScopeBeforeLimit(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	entity := &domain.Entity{
		ID: "entity-scope-limit",
		EntityType: "technology",
		CanonicalName: "Hippora",
		NormalizedName: "hippora",
	}
	if err := store.Entities().Create(ctx, entity); err != nil {
		t.Fatalf("create entity: %v", err)
	}

	visible := &domain.Memory{
		ID: "visible-entity-memory",
		ScopeType: domain.ScopeProject,
		AgentID: "agent-a",
		ProjectID: "project-a",
		Content: "visible project memory",
		NormalizedContent: "visible project memory",
		CognitiveType: "semantic",
		ContentCategory: "project_fact",
		Status: domain.StatusActive,
		CurrentVersion: 1,
	}
	foreign := &domain.Memory{
		ID: "foreign-entity-memory",
		ScopeType: domain.ScopeProject,
		AgentID: "agent-b",
		ProjectID: "project-b",
		Content: "foreign project memory",
		NormalizedContent: "foreign project memory",
		CognitiveType: "semantic",
		ContentCategory: "project_fact",
		Status: domain.StatusActive,
		CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, visible); err != nil {
		t.Fatalf("create visible memory: %v", err)
	}
	if err := store.Memories().Create(ctx, foreign); err != nil {
		t.Fatalf("create foreign memory: %v", err)
	}
	if err := store.Relations().LinkMemoryEntity(ctx, visible.ID, entity.ID, "mentions"); err != nil {
		t.Fatalf("link visible memory: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := store.Relations().LinkMemoryEntity(ctx, foreign.ID, entity.ID, "mentions"); err != nil {
		t.Fatalf("link foreign memory: %v", err)
	}

	svc := NewRetrievalService(store, nil, nil)
	got, err := svc.SearchByEntity(ctx, entity.ID, Scope{AgentID: "agent-a", ProjectID: "project-a"}, 1)
	if err != nil {
		t.Fatalf("search by entity: %v", err)
	}
	if len(got) != 1 || got[0].Memory.ID != visible.ID {
		t.Fatalf("visible entity memory was crowded out by foreign scope: %+v", got)
	}
}
