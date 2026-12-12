package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func TestConsolidationMergePreservesSourcesAndRewiresRelations(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "source-aware-merge.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	scope := domain.Scope{Type: domain.ScopeProject, ID: "source-aware-merge"}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	memories := []domain.Memory{
		{ID: "survivor", Type: "fact", Content: "survivor before merge", Scope: scope, Importance: .5, Confidence: .8, Status: domain.MemoryActive, SourceRef: "source://survivor", SourceRefs: []string{"source://survivor", "source://shared"}, CreatedAt: now, UpdatedAt: now},
		{ID: "duplicate", Type: "fact", Content: "duplicate before merge", Scope: scope, Importance: .5, Confidence: .8, Status: domain.MemoryActive, SourceRef: "source://duplicate", SourceRefs: []string{"source://duplicate", "source://shared", "source://duplicate-extra"}, CreatedAt: now, UpdatedAt: now},
		{ID: "external", Type: "fact", Content: "external fact", Scope: scope, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now},
	}
	for _, memory := range memories {
		if err := store.CreateMemory(ctx, memory); err != nil { t.Fatalf("create %s: %v", memory.ID, err) }
	}
	relationMetadata := map[string]string{"evidence": "same"}
	relations := []domain.MemoryRelation{
		{ID: "relation-a", From: "duplicate", To: "external", Type: domain.RelationSupports, Weight: .7, Metadata: relationMetadata, CreatedAt: now},
		{ID: "relation-b", From: "survivor", To: "external", Type: domain.RelationSupports, Weight: .7, Metadata: relationMetadata, CreatedAt: now},
		{ID: "relation-c", From: "external", To: "duplicate", Type: domain.RelationRelatedTo, Weight: .4, Metadata: map[string]string{"direction": "incoming"}, CreatedAt: now},
		{ID: "relation-internal-a", From: "duplicate", To: "survivor", Type: domain.RelationDuplicates, Weight: .8, CreatedAt: now},
		{ID: "relation-internal-b", From: "survivor", To: "duplicate", Type: domain.RelationRelatedTo, Weight: .5, CreatedAt: now},
	}
	for _, relation := range relations {
		if err := store.CreateRelation(ctx, relation); err != nil { t.Fatalf("create relation %s: %v", relation.ID, err) }
	}

	var next atomic.Uint64
	executor := application.NewConsolidationExecutor(store, func() (string, error) {
		return fmt.Sprintf("memory-merge-%d", next.Add(1)), nil
	})
	proposed := domain.MemoryCandidate{
		Type: "fact", Content: "canonical merged statement", Importance: .9, Confidence: .95,
		SourceRefs: []string{"source://proposal", "source://shared"},
	}
	request := domain.ConsolidationRequest{
		PlanID: "source-aware-merge-plan", Fingerprint: "source-aware-merge-fingerprint",
		IdempotencyKey: "source-aware-merge/key", Scope: scope,
		Candidate: domain.MemoryCandidate{Type: "fact", Content: "merge candidate", Importance: .5, Confidence: .8},
		Action: domain.ConsolidationMerge, Targets: []domain.ConsolidationTarget{
			{MemoryID: "survivor", Scope: scope, ExpectedUpdatedAt: now},
			{MemoryID: "duplicate", Scope: scope, ExpectedUpdatedAt: now},
		},
		SurvivorID: "survivor", Proposed: &proposed,
	}
	first, err := executor.ExecuteConsolidation(ctx, request)
	if err != nil { t.Fatalf("execute merge: %v", err) }
	if first.Status != domain.ConsolidationApplied || first.ResultMemoryID != "survivor" {
		t.Fatalf("unexpected merge result: %+v", first)
	}

	survivor, err := store.GetMemory(ctx, "survivor")
	if err != nil { t.Fatal(err) }
	if survivor.Content != proposed.Content || survivor.SourceRef != "source://survivor" {
		t.Fatalf("survivor fields were not preserved/applied: %+v", survivor)
	}
	wantSources := []string{"source://survivor", "source://shared", "source://duplicate", "source://duplicate-extra", "source://proposal"}
	if fmt.Sprint(survivor.CanonicalSourceRefs()) != fmt.Sprint(wantSources) {
		t.Fatalf("merged source refs = %v, want %v", survivor.CanonicalSourceRefs(), wantSources)
	}
	duplicate, err := store.GetMemory(ctx, "duplicate")
	if err != nil { t.Fatal(err) }
	if duplicate.Status != domain.MemoryArchived || fmt.Sprint(duplicate.CanonicalSourceRefs()) != fmt.Sprint([]string{"source://duplicate", "source://shared", "source://duplicate-extra"}) {
		t.Fatalf("duplicate should remain archived with its source history: %+v", duplicate)
	}

	outgoing, err := store.ListRelationsFrom(ctx, "survivor", 20)
	if err != nil { t.Fatal(err) }
	incoming, err := store.ListRelationsTo(ctx, "survivor", 20)
	if err != nil { t.Fatal(err) }
	if len(outgoing) != 1 || outgoing[0].ID != "relation-a" || outgoing[0].To != "external" {
		t.Fatalf("outgoing relations after merge = %+v", outgoing)
	}
	if len(incoming) != 1 || incoming[0].ID != "relation-c" || incoming[0].From != "external" {
		t.Fatalf("incoming relations after merge = %+v", incoming)
	}
	if _, err := store.GetRelation(ctx, "relation-b"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("duplicate collapsed relation should be removed, got %v", err)
	}
	for _, id := range []domain.RelationID{"relation-internal-a", "relation-internal-b"} {
		if _, err := store.GetRelation(ctx, id); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("internal relation %s should be removed, got %v", id, err)
		}
	}

	search, err := store.SearchMemories(ctx, domain.MemorySearchRequest{Query: "canonical merged", VisibleScopes: []domain.Scope{scope}, Limit: 10})
	if err != nil { t.Fatal(err) }
	found := false
	for _, item := range search {
		if item.ID == survivor.ID {
			found = true
			if fmt.Sprint(item.CanonicalSourceRefs()) != fmt.Sprint(wantSources) {
				t.Fatalf("retrieval dropped source refs: %v", item.CanonicalSourceRefs())
			}
		}
	}
	if !found { t.Fatal("merged survivor not found through FTS") }

	replayed, err := executor.ExecuteConsolidation(ctx, request)
	if err != nil { t.Fatalf("replay merge: %v", err) }
	if replayed.ResultMemoryID != first.ResultMemoryID || !replayed.AppliedAt.Equal(first.AppliedAt) {
		t.Fatalf("merge replay changed result: first=%+v replay=%+v", first, replayed)
	}
	outgoing, err = store.ListRelationsFrom(ctx, "survivor", 20)
	if err != nil || len(outgoing) != 1 {
		t.Fatalf("merge replay duplicated rewired relations: %+v err=%v", outgoing, err)
	}
}

func TestConsolidationMergeRelationCollisionNeedsReviewWithoutMutation(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "merge-conflict.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	scope := domain.Scope{Type: domain.ScopeProject, ID: "merge-conflict"}
	now := time.Date(2026, 12, 12, 11, 0, 0, 0, time.UTC)
	for _, memory := range []domain.Memory{
		{ID: "conflict-survivor", Type: "fact", Content: "survivor before", Scope: scope, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now},
		{ID: "conflict-duplicate", Type: "fact", Content: "duplicate before", Scope: scope, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now},
		{ID: "conflict-external", Type: "fact", Content: "external", Scope: scope, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateMemory(ctx, memory); err != nil { t.Fatal(err) }
	}
	for _, relation := range []domain.MemoryRelation{
		{ID: "conflict-edge-a", From: "conflict-survivor", To: "conflict-external", Type: domain.RelationSupports, Weight: .5, Metadata: map[string]string{"evidence": "survivor"}, CreatedAt: now},
		{ID: "conflict-edge-b", From: "conflict-duplicate", To: "conflict-external", Type: domain.RelationSupports, Weight: .5, Metadata: map[string]string{"evidence": "duplicate"}, CreatedAt: now},
	} {
		if err := store.CreateRelation(ctx, relation); err != nil { t.Fatal(err) }
	}

	var next atomic.Uint64
	executor := application.NewConsolidationExecutor(store, func() (string, error) {
		return fmt.Sprintf("merge-conflict-%d", next.Add(1)), nil
	})
	proposed := domain.MemoryCandidate{Type: "fact", Content: "should not be applied", Importance: .9, Confidence: .9}
	request := domain.ConsolidationRequest{
		PlanID: "relation-conflict-plan", Fingerprint: "relation-conflict-fingerprint",
		IdempotencyKey: "relation-conflict/key", Scope: scope,
		Candidate: domain.MemoryCandidate{Type: "fact", Content: "candidate", Importance: .5, Confidence: .8},
		Action: domain.ConsolidationMerge, SurvivorID: "conflict-survivor", Proposed: &proposed,
		Targets: []domain.ConsolidationTarget{
			{MemoryID: "conflict-survivor", Scope: scope, ExpectedUpdatedAt: now},
			{MemoryID: "conflict-duplicate", Scope: scope, ExpectedUpdatedAt: now},
		},
	}
	first, err := executor.ExecuteConsolidation(ctx, request)
	if err != nil { t.Fatalf("conflicting merge should be a recorded review decision: %v", err) }
	if first.Status != domain.ConsolidationNeedsReview || first.ResultMemoryID != "" || first.Reason == "" {
		t.Fatalf("unexpected conflict decision: %+v", first)
	}
	survivor, err := store.GetMemory(ctx, "conflict-survivor")
	if err != nil { t.Fatal(err) }
	duplicate, err := store.GetMemory(ctx, "conflict-duplicate")
	if err != nil { t.Fatal(err) }
	if survivor.Content != "survivor before" || duplicate.Content != "duplicate before" ||
		survivor.Status != domain.MemoryActive || duplicate.Status != domain.MemoryActive {
		t.Fatalf("conflict mutated canonical Memories: survivor=%+v duplicate=%+v", survivor, duplicate)
	}
	outgoingSurvivor, err := store.ListRelationsFrom(ctx, "conflict-survivor", 10)
	if err != nil { t.Fatal(err) }
	outgoingDuplicate, err := store.ListRelationsFrom(ctx, "conflict-duplicate", 10)
	if err != nil { t.Fatal(err) }
	if len(outgoingSurvivor) != 1 || len(outgoingDuplicate) != 1 {
		t.Fatalf("conflict changed relation graph: survivor=%+v duplicate=%+v", outgoingSurvivor, outgoingDuplicate)
	}
	operation, err := store.FindOperationByIdempotencyKey(ctx, request.IdempotencyKey)
	if err != nil { t.Fatal(err) }
	if operation.ResultStatus != domain.ConsolidationNeedsReview || operation.Summary != first.Reason {
		t.Fatalf("review decision was not recorded with its reason: %+v result=%+v", operation, first)
	}

	replayed, err := executor.ExecuteConsolidation(ctx, request)
	if err != nil { t.Fatalf("replay review decision: %v", err) }
	if replayed.Status != first.Status || replayed.Reason != first.Reason {
		t.Fatalf("review replay changed decision: first=%+v replay=%+v", first, replayed)
	}
	conflicting := request
	conflicting.Fingerprint = "different-fingerprint"
	if _, err := executor.ExecuteConsolidation(ctx, conflicting); !errors.Is(err, ports.ErrIdempotencyConflict) {
		t.Fatalf("same key with a changed fingerprint should conflict, got %v", err)
	}
}
