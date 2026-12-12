package application_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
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

type fixtureRetrievalRoute struct {
	name string
	memories []domain.Memory
	err error
	limitSeen int
}

func (r *fixtureRetrievalRoute) Name() string { return r.name }
func (r *fixtureRetrievalRoute) Search(_ context.Context,request domain.MemorySearchRequest)([]domain.Memory,error) {
	r.limitSeen=request.Limit
	if r.err!=nil { return nil,r.err }
	return append([]domain.Memory(nil),r.memories...),nil
}

func TestRetrievalFusesIndependentRoutesWithRRFAndReappliesScope(t *testing.T) {
	store:=openRetrievalStore(t)
	ctx:=context.Background()
	visible:=domain.Scope{Type:domain.ScopeProject,ID:"project-rrf"}
	hiddenScope:=domain.Scope{Type:domain.ScopeProject,ID:"project-secret"}

	ftsFirst:=seedCoreMemory(t,store,"rrf-fts-first","rrfanchor first keyword memory",visible,domain.MemoryActive)
	shared:=seedCoreMemory(t,store,"rrf-shared","rrfanchor shared keyword memory",visible,domain.MemoryActive)
	semanticOnly:=seedCoreMemory(t,store,"rrf-semantic-only","semantic route only candidate",visible,domain.MemoryActive)
	hidden:=seedCoreMemory(t,store,"rrf-hidden","secret cross project candidate",hiddenScope,domain.MemoryActive)
	deleted:=seedCoreMemory(t,store,"rrf-deleted","deleted candidate",visible,domain.MemoryActive)
	deleted.Status=domain.MemoryDeleted
	deletedAt:=time.Now().UTC()
	deleted.DeletedAt=&deletedAt
	if err:=store.UpdateMemory(ctx,deleted);err!=nil { t.Fatal(err) }
	archived:=seedCoreMemory(t,store,"rrf-archived","archived candidate",visible,domain.MemoryArchived)

	semanticRoute:=&fixtureRetrievalRoute{
		name:"semantic",
		memories:[]domain.Memory{shared,shared,semanticOnly,hidden,deleted,archived},
	}
	service,err:=application.NewRetrievalServiceWithRoutes(store,[]ports.MemorySearchRoute{semanticRoute})
	if err!=nil { t.Fatalf("create multi-route retrieval service: %v",err) }
	result,err:=service.Search(ctx,application.RetrievalInput{
		Query:"rrfanchor",
		VisibleScopes:[]domain.Scope{visible},
		TopK:10,
		CandidateLimit:37,
		RRFConstant:60,
		MaxGraphDepth:1,
	})
	if err!=nil { t.Fatalf("search with RRF: %v",err) }
	if semanticRoute.limitSeen!=37 { t.Fatalf("route candidate limit = %d, want 37",semanticRoute.limitSeen) }
	if len(result.Items)!=3 { t.Fatalf("fused results = %d, want 3: %+v",len(result.Items),result.Items) }

	if result.Items[0].Memory.ID!=shared.ID {
		t.Fatalf("shared result should rank first after two-route RRF, got %q",result.Items[0].Memory.ID)
	}
	tailIDs:=map[domain.MemoryID]bool{
		result.Items[1].Memory.ID:true,
		result.Items[2].Memory.ID:true,
	}
	if !tailIDs[ftsFirst.ID] || !tailIDs[semanticOnly.ID] {
		t.Fatalf("unexpected RRF tail candidates: %v, %v",result.Items[1].Memory.ID,result.Items[2].Memory.ID)
	}
	if len(result.Items[0].MatchedRoutes)!=2 || result.Items[0].MatchedRoutes[0]!="fts5" || result.Items[0].MatchedRoutes[1]!="semantic" {
		t.Fatalf("shared result route provenance = %v",result.Items[0].MatchedRoutes)
	}
	if result.Items[0].Score<=result.Items[1].Score || result.Items[0].Score<=result.Items[2].Score || result.Items[1].Score!=result.Items[2].Score {
		t.Fatalf("RRF scores should rank shared result first and give equal single-route scores: %+v",result.Items)
	}
	for _,item:=range result.Items {
		if item.Memory.ID==hidden.ID || item.Memory.ID==deleted.ID || item.Memory.ID==archived.ID {
			t.Fatalf("non-visible memory leaked from optional route: %s",item.Memory.ID)
		}
	}
}

func TestRetrievalIncludesArchivedAcrossEveryRouteOnlyWhenRequested(t *testing.T) {
	store:=openRetrievalStore(t)
	ctx:=context.Background()
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-archived-route"}
	active:=seedCoreMemory(t,store,"route-active","archivequery active memory",scope,domain.MemoryActive)
	archived:=seedCoreMemory(t,store,"route-archived","archived vector candidate",scope,domain.MemoryArchived)

	route:=&fixtureRetrievalRoute{name:"semantic",memories:[]domain.Memory{archived,active}}
	service,err:=application.NewRetrievalServiceWithRoutes(store,[]ports.MemorySearchRoute{route})
	if err!=nil { t.Fatal(err) }

	activeOnly,err:=service.Search(ctx,application.RetrievalInput{
		Query:"archivequery",VisibleScopes:[]domain.Scope{scope},TopK:10,
	})
	if err!=nil { t.Fatal(err) }
	if hasRetrieved(activeOnly.Items,string(archived.ID)) { t.Fatal("archived memory leaked when IncludeArchived=false") }

	withArchived,err:=service.Search(ctx,application.RetrievalInput{
		Query:"archivequery",VisibleScopes:[]domain.Scope{scope},TopK:10,IncludeArchived:true,
	})
	if err!=nil { t.Fatal(err) }
	if !hasRetrieved(withArchived.Items,string(archived.ID)) { t.Fatal("archived memory was excluded when IncludeArchived=true") }
}

func TestRetrievalRouteFailureIsNotSilentlyIgnored(t *testing.T) {
	store:=openRetrievalStore(t)
	route:=&fixtureRetrievalRoute{name:"semantic",err:errors.New("embedding service unavailable")}
	service,err:=application.NewRetrievalServiceWithRoutes(store,[]ports.MemorySearchRoute{route})
	if err!=nil { t.Fatal(err) }
	_,err=service.Search(context.Background(),application.RetrievalInput{
		Query:"query",VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}},
	})
	if err==nil || !strings.Contains(err.Error(),"semantic") {
		t.Fatalf("route failure should be surfaced, got %v",err)
	}
}

func TestRetrievalRejectsDuplicateRouteNames(t *testing.T) {
	store:=openRetrievalStore(t)
	first:=&fixtureRetrievalRoute{name:"semantic"}
	second:=&fixtureRetrievalRoute{name:"semantic"}
	if _,err:=application.NewRetrievalServiceWithRoutes(store,[]ports.MemorySearchRoute{first,second});err==nil {
		t.Fatal("duplicate retrieval route names must be rejected")
	}
}

type fixtureMemoryReranker struct {
	ordered []domain.MemoryID
	err error
	query string
	candidateIDs []domain.MemoryID
}

func (r *fixtureMemoryReranker) Rerank(_ context.Context,query string,candidates []domain.Memory)([]domain.MemoryID,error) {
	r.query=query
	r.candidateIDs=make([]domain.MemoryID,0,len(candidates))
	for _,candidate:=range candidates { r.candidateIDs=append(r.candidateIDs,candidate.ID) }
	if r.err!=nil { return nil,r.err }
	return append([]domain.MemoryID(nil),r.ordered...),nil
}

func TestRetrievalRerankerReordersCandidatesAndPreservesProvenance(t *testing.T) {
	store:=openRetrievalStore(t)
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-rerank"}
	first:=seedCoreMemory(t,store,"rerank-first","rerankmarker first candidate",scope,domain.MemoryActive)
	second:=seedCoreMemory(t,store,"rerank-second","rerankmarker second candidate",scope,domain.MemoryActive)
	reranker:=&fixtureMemoryReranker{ordered:[]domain.MemoryID{second.ID,first.ID}}
	service,err:=application.NewRetrievalServiceWithRoutesAndReranker(store,nil,reranker)
	if err!=nil { t.Fatal(err) }
	result,err:=service.Search(context.Background(),application.RetrievalInput{Query:"rerankmarker",VisibleScopes:[]domain.Scope{scope},TopK:1})
	if err!=nil { t.Fatalf("search with reranker: %v",err) }
	if reranker.query!="rerankmarker" { t.Fatalf("reranker query = %q",reranker.query) }
	if len(reranker.candidateIDs)!=2 { t.Fatalf("reranker saw %d candidates, want 2",len(reranker.candidateIDs)) }
	if len(result.Items)!=1 || result.Items[0].Memory.ID!=second.ID { t.Fatalf("reranker order was not applied before TopK: %+v",result.Items) }
	if len(result.Items[0].MatchedRoutes)==0 || result.Items[0].MatchedRoutes[0]!="fts5" { t.Fatalf("reranking lost route provenance: %+v",result.Items[0]) }
	if len(result.Context.MemoryIDs)!=1 || result.Context.MemoryIDs[0]!=second.ID { t.Fatalf("context bundle did not follow reranked order: %+v",result.Context) }
}

func TestRetrievalRerankerMustReturnExactCandidatePermutation(t *testing.T) {
	tests:=map[string][]domain.MemoryID{
		"unknown-id":{"unknown"},
		"duplicate-id":{"rerank-permutation-a","rerank-permutation-a"},
		"missing-id":{"rerank-permutation-a"},
	}
	for name,ordered:=range tests {
		t.Run(name,func(t *testing.T) {
			store:=openRetrievalStore(t)
			scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-rerank-validation"}
			seedCoreMemory(t,store,"rerank-permutation-a","rerankvalidation first",scope,domain.MemoryActive)
			seedCoreMemory(t,store,"rerank-permutation-b","rerankvalidation second",scope,domain.MemoryActive)
			service,err:=application.NewRetrievalServiceWithRoutesAndReranker(store,nil,&fixtureMemoryReranker{ordered:ordered})
			if err!=nil { t.Fatal(err) }
			_,err=service.Search(context.Background(),application.RetrievalInput{Query:"rerankvalidation",VisibleScopes:[]domain.Scope{scope},TopK:10})
			if err==nil { t.Fatal("invalid reranker permutation should be rejected") }
		})
	}
}

func TestRetrievalRerankerFailureIsSurfaced(t *testing.T) {
	store:=openRetrievalStore(t)
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-rerank-error"}
	seedCoreMemory(t,store,"rerank-error","rerankerror candidate",scope,domain.MemoryActive)
	service,err:=application.NewRetrievalServiceWithRoutesAndReranker(store,nil,&fixtureMemoryReranker{err:errors.New("model unavailable")})
	if err!=nil { t.Fatal(err) }
	_,err=service.Search(context.Background(),application.RetrievalInput{Query:"rerankerror",VisibleScopes:[]domain.Scope{scope},TopK:10})
	if err==nil || !strings.Contains(err.Error(),"model unavailable") { t.Fatalf("reranker failure should be surfaced, got %v",err) }
}


func TestRetrievalFollowsSupersedesOnlyFromOldMemoryToReplacement(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "supersedes-policy"}
	replacement := seedCoreMemory(t, store, "replacement", "replacementfactmarker current statement", scope, domain.MemoryActive)
	old := seedCoreMemory(t, store, "superseded", "legacyarchivemarker prior statement", scope, domain.MemoryActive)
	if err := store.CreateRelation(ctx, domain.MemoryRelation{
		ID: "replacement-supersedes-old", From: replacement.ID, To: old.ID,
		Type: domain.RelationSupersedes, Weight: .9,
	}); err != nil { t.Fatal(err) }
	service, err := application.NewRetrievalServiceWithRoutes(store, nil)
	if err != nil { t.Fatal(err) }
	fromOld, err := service.Search(ctx, application.RetrievalInput{
		Query: "legacyarchivemarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, MaxGraphDepth: 1,
	})
	if err != nil { t.Fatal(err) }
	foundReplacement := false
	for _, item := range fromOld.Items {
		if item.Memory.ID == replacement.ID && item.Depth == 1 {
			foundReplacement = true
			if len(item.RelationIDs) != 1 || item.RelationIDs[0] != "replacement-supersedes-old" {
				t.Fatalf("supersedes provenance lost: %+v", item)
			}
		}
	}
	if !foundReplacement { t.Fatalf("old Memory should discover its replacement: %+v", fromOld.Items) }

	fromReplacement, err := service.Search(ctx, application.RetrievalInput{
		Query: "replacementfactmarker", VisibleScopes: []domain.Scope{scope}, TopK: 10, MaxGraphDepth: 1,
	})
	if err != nil { t.Fatal(err) }
	for _, item := range fromReplacement.Items {
		if item.Memory.ID == old.ID && item.Depth > 0 {
			t.Fatalf("replacement should not traverse into superseded Memory: %+v", fromReplacement.Items)
		}
	}
}

func TestRetrievalDoesNotTraverseDuplicateRelations(t *testing.T) {
	store := openRetrievalStore(t)
	ctx := context.Background()
	scope := domain.Scope{Type: domain.ScopeProject, ID: "duplicate-policy"}
	seedCoreMemory(t, store, "duplicate-root", "unique anchor for duplicate policy", scope, domain.MemoryActive)
	duplicate := seedCoreMemory(t, store, "duplicate-target", "duplicate body must not be expanded", scope, domain.MemoryActive)
	if err := store.CreateRelation(ctx, domain.MemoryRelation{
		ID: "duplicate-edge", From: "duplicate-root", To: duplicate.ID,
		Type: domain.RelationDuplicates, Weight: .95,
	}); err != nil { t.Fatal(err) }
	service, err := application.NewRetrievalServiceWithRoutes(store, nil)
	if err != nil { t.Fatal(err) }
	result, err := service.Search(ctx, application.RetrievalInput{
		Query: "unique anchor", VisibleScopes: []domain.Scope{scope}, TopK: 10, MaxGraphDepth: 1,
	})
	if err != nil { t.Fatal(err) }
	for _, item := range result.Items {
		if item.Memory.ID == duplicate.ID { t.Fatalf("duplicates relation was traversed: %+v", result.Items) }
	}
}
