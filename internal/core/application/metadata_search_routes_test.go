package application_test

import (
	"context"
	"testing"
	"time"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func TestMetadataSearchRoutesMatchEntityAndTag(t *testing.T) {
	store := openRetrievalStore(t)
	scope := domain.Scope{Type:domain.ScopeProject, ID:"metadata-routes"}
	visible := domain.Memory{ID:"metadata-visible", Type:"fact", Content:"unrelated content", Scope:scope, Importance:0.7, Confidence:0.9, Status:domain.MemoryActive, Entities:[]string{"HipporaMem"}, Tags:[]string{"Agent Memory", "Architecture"}}
	if err := store.CreateMemory(context.Background(), visible); err != nil { t.Fatal(err) }
	hidden := visible
	hidden.ID = "metadata-hidden"
	hidden.Scope = domain.Scope{Type:domain.ScopeProject, ID:"other-project"}
	if err := store.CreateMemory(context.Background(), hidden); err != nil { t.Fatal(err) }
	deleted := visible
	deleted.ID = "metadata-deleted"
	deleted.Status = domain.MemoryDeleted
	if err := store.CreateMemory(context.Background(), deleted); err != nil { t.Fatal(err) }

	routes, err := application.NewMetadataSearchRoutes(store)
	if err != nil { t.Fatal(err) }
	byName := map[string]ports.MemorySearchRoute{}
	for _, route := range routes { byName[route.Name()] = route }
	request := domain.MemorySearchRequest{Query:"hipporamem", VisibleScopes:[]domain.Scope{scope}, Limit:10}
	entities, err := byName["entity"].Search(context.Background(), request)
	if err != nil { t.Fatal(err) }
	if len(entities) != 1 || entities[0].ID != visible.ID { t.Fatalf("entity results = %v", memoryIDs(entities)) }
	request.Query = "architecture"
	tags, err := byName["tag"].Search(context.Background(), request)
	if err != nil { t.Fatal(err) }
	if len(tags) != 1 || tags[0].ID != visible.ID { t.Fatalf("tag results = %v", memoryIDs(tags)) }
}

func TestRecencyRouteOrdersByLastAccessAndUpdatedAt(t *testing.T) {
	store := openRetrievalStore(t)
	scope := domain.Scope{Type:domain.ScopeProject, ID:"recency-route"}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	older := domain.Memory{ID:"recent-older", Type:"fact", Content:"older", Scope:scope, Importance:0.5, Confidence:0.8, Status:domain.MemoryActive, CreatedAt:base, UpdatedAt:base}
	newer := domain.Memory{ID:"recent-newer", Type:"fact", Content:"newer", Scope:scope, Importance:0.5, Confidence:0.8, Status:domain.MemoryActive, CreatedAt:base, UpdatedAt:base.Add(2*time.Hour)}
	accessed := domain.Memory{ID:"recent-accessed", Type:"fact", Content:"accessed", Scope:scope, Importance:0.5, Confidence:0.8, Status:domain.MemoryActive, CreatedAt:base, UpdatedAt:base.Add(time.Hour)}
	lastAccess := base.Add(3*time.Hour)
	accessed.LastAccessedAt = &lastAccess
	for _, memory := range []domain.Memory{older,newer,accessed} { if err := store.CreateMemory(context.Background(), memory); err != nil { t.Fatal(err) } }
	routes, err := application.NewMetadataSearchRoutes(store)
	if err != nil { t.Fatal(err) }
	var recency ports.MemorySearchRoute
	for _, route := range routes { if route.Name()=="recency" { recency=route } }
	results, err := recency.Search(context.Background(), domain.MemorySearchRequest{VisibleScopes:[]domain.Scope{scope}, Limit:10})
	if err != nil { t.Fatal(err) }
	if len(results)!=3 || results[0].ID!=accessed.ID || results[1].ID!=newer.ID || results[2].ID!=older.ID { t.Fatalf("recency order = %v", memoryIDs(results)) }
}

func TestMetadataRoutesParticipateInRRFAndRespectArchivedFlag(t *testing.T) {
	store := openRetrievalStore(t)
	scope := domain.Scope{Type:domain.ScopeProject, ID:"metadata-rrf"}
	active := domain.Memory{ID:"metadata-active", Type:"fact", Content:"no lexical overlap", Scope:scope, Importance:0.5, Confidence:0.8, Status:domain.MemoryActive, Entities:[]string{"Hippora"}}
	archived := domain.Memory{ID:"metadata-archived", Type:"fact", Content:"archived", Scope:scope, Importance:0.5, Confidence:0.8, Status:domain.MemoryArchived, Entities:[]string{"Hippora"}}
	for _, memory := range []domain.Memory{active,archived} { if err:=store.CreateMemory(context.Background(),memory);err!=nil { t.Fatal(err) } }
	routes,err:=application.NewMetadataSearchRoutes(store)
	if err!=nil { t.Fatal(err) }
	service,err:=application.NewRetrievalServiceWithRoutes(store,routes)
	if err!=nil { t.Fatal(err) }
	activeOnly,err:=service.Search(context.Background(),application.RetrievalInput{Query:"Hippora",VisibleScopes:[]domain.Scope{scope},TopK:10,DisableGraphExpansion:true})
	if err!=nil { t.Fatal(err) }
	if len(activeOnly.Items)!=1 || activeOnly.Items[0].Memory.ID!=active.ID { t.Fatalf("active results = %v", retrievedIDs(activeOnly.Items)) }
	foundEntity := false
	for _, name := range activeOnly.Items[0].MatchedRoutes { if name=="entity" { foundEntity=true } }
	if !foundEntity { t.Fatalf("missing entity route provenance: %+v",activeOnly.Items[0]) }
	withArchived,err:=service.Search(context.Background(),application.RetrievalInput{Query:"Hippora",VisibleScopes:[]domain.Scope{scope},TopK:10,IncludeArchived:true,DisableGraphExpansion:true})
	if err!=nil { t.Fatal(err) }
	if !hasRetrieved(withArchived.Items,string(archived.ID)) { t.Fatalf("archived candidate excluded: %v",retrievedIDs(withArchived.Items)) }
}
