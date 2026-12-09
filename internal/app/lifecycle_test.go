package app

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

func TestResolverDuplicate(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// Seed an existing memory.
	seedMemory(t, store, domain.ID("m-exist"), "a", "p", "semantic", "project_fact", "Hippora Desktop 使用 SQLite 数据库")

	resolver := NewResolver(store, nil, nil)

	cand := &domain.Candidate{
		Content:         "Hippora Desktop 使用 SQLite 数据库",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.9,
		Importance:      0.8,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Kind != domain.ResolutionDuplicate {
		t.Errorf("kind = %q, want duplicate", res.Kind)
	}
	if res.Existing == nil || res.Existing.ID != "m-exist" {
		t.Errorf("existing not matched, got %+v", res.Existing)
	}
}

func TestResolverNew(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	resolver := NewResolver(store, nil, nil)

	cand := &domain.Candidate{
		Content:         "一个全新的记忆内容",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.9,
		Importance:      0.8,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Kind != domain.ResolutionNew {
		t.Errorf("kind = %q, want new", res.Kind)
	}
}

func TestResolverSemanticSupersede(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m-old"), "a", "p", "semantic", "project_fact", "项目使用 SQLite 数据库")

	// A model that reports "supersede" for the comparison.
	model := &fakeModel{compareKind: domain.ResolutionSupersede}
	resolver := NewResolver(store, model, nil)

	cand := &domain.Candidate{
		Content:         "项目改用 PostgreSQL 数据库",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.95,
		Importance:      0.9,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Kind != domain.ResolutionSupersede {
		t.Fatalf("kind = %q, want supersede", res.Kind)
	}

	// Apply: the old memory should be superseded, new memory created.
	evt := &domain.Event{ID: "evt-1", AgentID: "a", ProjectID: "p", SourceRef: "s/1"}
	if err := resolver.ApplyResolution(ctx, evt, cand, res); err != nil {
		t.Fatalf("apply: %v", err)
	}

	old, _ := store.Memories().Get(ctx, domain.ID("m-old"))
	if old.Status != domain.StatusSuperseded {
		t.Errorf("old memory status = %q, want superseded", old.Status)
	}
}

func TestResolverConflict(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	seedMemory(t, store, domain.ID("m-old"), "a", "p", "semantic", "project_fact", "项目使用 SQLite")

	model := &fakeModel{compareKind: domain.ResolutionConflict}
	resolver := NewResolver(store, model, nil)

	cand := &domain.Candidate{
		Content:         "项目其实一直用 MySQL",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.5,
		Importance:      0.9,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Kind != domain.ResolutionConflict {
		t.Fatalf("kind = %q, want conflict", res.Kind)
	}

	evt := &domain.Event{ID: "evt-2", AgentID: "a", ProjectID: "p", SourceRef: "s/2"}
	if err := resolver.ApplyResolution(ctx, evt, cand, res); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// A pending_review memory should have been created (conflict kept for review).
	found, _ := store.Memories().Search(ctx, "MySQL", domain.SearchFilter{AgentID: "a", ProjectID: "p", IncludeArchived: true}, 10)
	if len(found) == 0 {
		t.Fatal("expected a pending_review memory for the conflict")
	}
	if found[0].Memory.Status != domain.StatusPendingReview {
		t.Errorf("conflict memory status = %q, want pending_review", found[0].Memory.Status)
	}
}


func TestProjectRefinementDoesNotMutateGlobalMemory(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	global := &domain.Memory{
		ID: "global-preference", ScopeType: domain.ScopePersonal, AgentID: "agent-a",
		Content: "The user prefers concise answers.", NormalizedContent: "The user prefers concise answers.",
		CognitiveType: "semantic", ContentCategory: "user_preference",
		Status: domain.StatusActive, CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, global); err != nil {
		t.Fatalf("seed global memory: %v", err)
	}

	resolver := NewResolver(store, &fakeModel{compareKind: domain.ResolutionRefine}, nil)
	candidate := &domain.Candidate{
		Content: "The user prefers concise technical answers with concrete examples.",
		CognitiveType: "semantic", ContentCategory: "user_preference",
		Confidence: 0.95, Importance: 0.9,
	}
	scope := Scope{AgentID: "agent-b", ProjectID: "project-1"}
	resolution, err := resolver.Resolve(ctx, candidate, scope)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolution.Kind != domain.ResolutionRefine || resolution.Existing == nil {
		t.Fatalf("resolution = %+v, want refine of global memory", resolution)
	}

	evt := &domain.Event{
		ID: "evt-project-refine", ScopeType: domain.ScopeProject,
		AgentID: scope.AgentID, ProjectID: scope.ProjectID, SourceRef: "session/project",
	}
	if err := resolver.ApplyResolution(ctx, evt, candidate, resolution); err != nil {
		t.Fatalf("apply resolution: %v", err)
	}

	gotGlobal, err := store.Memories().Get(ctx, global.ID)
	if err != nil {
		t.Fatalf("get global memory: %v", err)
	}
	if gotGlobal.Content != global.Content || gotGlobal.EffectiveScopeType() != domain.ScopePersonal {
		t.Fatalf("global memory was mutated: %+v", gotGlobal)
	}

	visible, err := store.Memories().List(ctx, domain.SearchFilter{
		AgentID: scope.AgentID, ProjectID: scope.ProjectID,
	}, nil, 20)
	if err != nil {
		t.Fatalf("list visible memories: %v", err)
	}
	foundProject := false
	for _, item := range visible {
		if item.Memory.EffectiveScopeType() == domain.ScopeProject &&
			item.Memory.ProjectID == scope.ProjectID &&
			item.Memory.Content == candidate.Content {
			foundProject = true
		}
	}
	if !foundProject {
		t.Fatalf("project-scoped refinement was not created: %+v", visible)
	}
}

