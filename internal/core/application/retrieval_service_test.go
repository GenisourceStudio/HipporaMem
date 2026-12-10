package application_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func openRetrievalStore(t *testing.T) *sqlitecore.Store {
	t.Helper()
	store, err := sqlitecore.Open(context.Background(), filepath.Join(t.TempDir(), "retrieval.db"))
	if err != nil { t.Fatalf("open retrieval store: %v", err) }
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func seedCoreMemory(t *testing.T, store *sqlitecore.Store, id, content string, scope domain.Scope, status domain.MemoryStatus) domain.Memory {
	t.Helper()
	memory := domain.Memory{
		ID:domain.MemoryID(id), Type:"fact", Content:content, Scope:scope,
		Importance:0.7, Confidence:0.9, Status:status,
	}
	if err := store.CreateMemory(context.Background(), memory); err != nil { t.Fatalf("create memory %s: %v", id, err) }
	return memory
}

func TestFTSSearchEnforcesVisibleScopesAndLifecycle(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	projectScope := domain.Scope{Type:domain.ScopeProject, ID:"project-a"}
	otherProject := domain.Scope{Type:domain.ScopeProject, ID:"project-b"}
	personal := domain.Scope{Type:domain.ScopePersonal}

	seedCoreMemory(t, store, "global", "Hippora SQLite memory engine", personal, domain.MemoryActive)
	seedCoreMemory(t, store, "project-visible", "Project A uses SQLite storage", projectScope, domain.MemoryActive)
	seedCoreMemory(t, store, "project-hidden", "Project B uses SQLite storage", otherProject, domain.MemoryActive)
	seedCoreMemory(t, store, "archived", "Archived SQLite design", projectScope, domain.MemoryArchived)
	deleted := seedCoreMemory(t, store, "deleted", "Deleted SQLite design", projectScope, domain.MemoryActive)
	deleted.Status = domain.MemoryDeleted
	deleted.DeletedAt = ptrTime(time.Now().UTC())
	if err := store.UpdateMemory(ctx, deleted); err != nil { t.Fatal(err) }

	visibleScopes := []domain.Scope{personal, projectScope}
	activeOnly, err := store.Memories().SearchMemories(ctx, domain.MemorySearchRequest{
		Query:"SQLite", VisibleScopes:visibleScopes, Limit:20,
	})
	if err != nil { t.Fatalf("FTS search: %v", err) }
	if !hasMemory(activeOnly, "global") || !hasMemory(activeOnly, "project-visible") {
		t.Fatalf("expected global and project results, got %v", memoryIDs(activeOnly))
	}
	if hasMemory(activeOnly, "project-hidden") || hasMemory(activeOnly, "archived") || hasMemory(activeOnly, "deleted") {
		t.Fatalf("scope/lifecycle filter leaked results: %v", memoryIDs(activeOnly))
	}

	withArchived, err := store.Memories().SearchMemories(ctx, domain.MemorySearchRequest{
		Query:"SQLite", VisibleScopes:visibleScopes, IncludeArchived:true, Limit:20,
	})
	if err != nil { t.Fatal(err) }
	if !hasMemory(withArchived, "archived") { t.Fatalf("archived memory not included: %v", memoryIDs(withArchived)) }
	if hasMemory(withArchived, "deleted") { t.Fatalf("deleted memory must remain excluded: %v", memoryIDs(withArchived)) }
}

func TestRetrievalExpandsGraphWithinVisibleScopesAndDepthBound(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-graph"}
	otherScope := domain.Scope{Type:domain.ScopeProject, ID:"other-project"}

	source := seedCoreMemory(t, store, "m-source", "HipporaGraph anchor fact", scope, domain.MemoryActive)
	first := seedCoreMemory(t, store, "m-first", "related memory without query term", scope, domain.MemoryActive)
	second := seedCoreMemory(t, store, "m-second", "second hop memory without query term", scope, domain.MemoryActive)
	hidden := seedCoreMemory(t, store, "m-hidden", "cross project relation must not leak", otherScope, domain.MemoryActive)

	relations := []domain.MemoryRelation{
		{ID:"r-source-first", From:source.ID, To:first.ID, Type:domain.RelationRelatedTo, Weight:0.9},
		{ID:"r-first-second", From:first.ID, To:second.ID, Type:domain.RelationSupports, Weight:0.8},
		{ID:"r-source-hidden", From:source.ID, To:hidden.ID, Type:domain.RelationRelatedTo, Weight:1.0},
	}
	for _, relation := range relations {
		if err := store.CreateRelation(ctx, relation); err != nil { t.Fatalf("create relation %s: %v", relation.ID, err) }
	}

	service := application.NewRetrievalService(store)
	depthOne, err := service.Search(ctx, application.RetrievalInput{
		Query:"HipporaGraph", VisibleScopes:[]domain.Scope{scope}, TopK:10, MaxGraphDepth:1,
	})
	if err != nil { t.Fatalf("depth-one retrieval: %v", err) }
	if !hasRetrieved(depthOne.Items, "m-source") || !hasRetrieved(depthOne.Items, "m-first") {
		t.Fatalf("depth-one retrieval missed direct/one-hop memories: %v", retrievedIDs(depthOne.Items))
	}
	if hasRetrieved(depthOne.Items, "m-second") || hasRetrieved(depthOne.Items, "m-hidden") {
		t.Fatalf("depth-one retrieval exceeded depth or leaked scope: %v", retrievedIDs(depthOne.Items))
	}

	depthTwo, err := service.Search(ctx, application.RetrievalInput{
		Query:"HipporaGraph", VisibleScopes:[]domain.Scope{scope}, TopK:10, MaxGraphDepth:2,
	})
	if err != nil { t.Fatalf("depth-two retrieval: %v", err) }
	if !hasRetrieved(depthTwo.Items, "m-second") { t.Fatalf("depth-two retrieval missed second hop: %v", retrievedIDs(depthTwo.Items)) }
	if hasRetrieved(depthTwo.Items, "m-hidden") { t.Fatalf("graph expansion leaked hidden scope: %v", retrievedIDs(depthTwo.Items)) }
}

func TestRetrievalDoesNotTraverseThroughDeletedMemories(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-deleted"}
	source := seedCoreMemory(t, store, "source", "Graph traversal root marker", scope, domain.MemoryActive)
	middle := seedCoreMemory(t, store, "middle", "deleted middle node", scope, domain.MemoryActive)
	end := seedCoreMemory(t, store, "end", "reachable only through deleted middle", scope, domain.MemoryActive)

	if err := store.CreateRelation(ctx, domain.MemoryRelation{ID:"source-middle", From:source.ID, To:middle.ID, Type:domain.RelationRelatedTo, Weight:1}); err != nil { t.Fatal(err) }
	if err := store.CreateRelation(ctx, domain.MemoryRelation{ID:"middle-end", From:middle.ID, To:end.ID, Type:domain.RelationRelatedTo, Weight:1}); err != nil { t.Fatal(err) }
	middle.Status = domain.MemoryDeleted
	deletedAt := time.Now().UTC()
	middle.DeletedAt = &deletedAt
	if err := store.UpdateMemory(ctx, middle); err != nil { t.Fatal(err) }

	service := application.NewRetrievalService(store)
	result, err := service.Search(ctx, application.RetrievalInput{
		Query:"traversal root marker", VisibleScopes:[]domain.Scope{scope}, TopK:10, MaxGraphDepth:2,
	})
	if err != nil { t.Fatal(err) }
	if hasRetrieved(result.Items, "middle") || hasRetrieved(result.Items, "end") {
		t.Fatalf("retrieval traversed through deleted memory: %v", retrievedIDs(result.Items))
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func hasMemory(memories []domain.Memory, id string) bool {
	for _, memory := range memories { if string(memory.ID) == id { return true } }
	return false
}

func memoryIDs(memories []domain.Memory) []string {
	ids := make([]string, 0, len(memories))
	for _, memory := range memories { ids = append(ids, string(memory.ID)) }
	return ids
}

func hasRetrieved(items []application.RetrievalItem, id string) bool {
	for _, item := range items { if string(item.Memory.ID) == id { return true } }
	return false
}

func retrievedIDs(items []application.RetrievalItem) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items { ids = append(ids, string(item.Memory.ID)) }
	return ids
}

func TestRetrievalContextBundleHonorsTokenBudget(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-context"}
	seedCoreMemory(t, store, "context-a", "retrievalbudget first fact", scope, domain.MemoryActive)
	seedCoreMemory(t, store, "context-b", "retrievalbudget second fact", scope, domain.MemoryActive)

	estimator := application.TokenEstimator(func(text string) int {
		if strings.TrimSpace(text) == "" { return 0 }
		return 1
	})
	service := application.NewRetrievalService(store, estimator)
	result, err := service.Search(ctx, application.RetrievalInput{
		Query:"retrievalbudget", VisibleScopes:[]domain.Scope{scope}, TopK:10, TokenBudget:1,
	})
	if err != nil { t.Fatalf("retrieval with token budget: %v", err) }
	if len(result.Items) != 2 { t.Fatalf("retrieved items = %d, want 2", len(result.Items)) }
	if len(result.Context.MemoryIDs) != 1 { t.Fatalf("context memory IDs = %v, want one item", result.Context.MemoryIDs) }
	if result.Context.EstimatedTokens != 1 || result.Context.TokenBudget != 1 {
		t.Fatalf("unexpected context budget accounting: %+v", result.Context)
	}
	if !result.Context.Truncated { t.Fatal("context should be marked truncated when an item is omitted") }
	if strings.TrimSpace(result.Context.Text) == "" { t.Fatal("context text should not be empty") }
}

func TestRetrievalContextBundleWithoutBudgetIncludesAllItems(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-context-all"}
	seedCoreMemory(t, store, "context-all-a", "contextcomplete first fact", scope, domain.MemoryActive)
	seedCoreMemory(t, store, "context-all-b", "contextcomplete second fact", scope, domain.MemoryActive)

	service := application.NewRetrievalService(store, func(text string) int { return len([]rune(text)) })
	result, err := service.Search(ctx, application.RetrievalInput{
		Query:"contextcomplete", VisibleScopes:[]domain.Scope{scope}, TopK:10,
	})
	if err != nil { t.Fatal(err) }
	if len(result.Context.MemoryIDs) != 2 { t.Fatalf("context IDs = %v, want both memories", result.Context.MemoryIDs) }
	if result.Context.Truncated { t.Fatal("unbounded context should not be marked truncated") }
	if result.Context.EstimatedTokens <= 0 || result.Context.TokenBudget != 0 {
		t.Fatalf("unexpected unbounded context accounting: %+v", result.Context)
	}
}
