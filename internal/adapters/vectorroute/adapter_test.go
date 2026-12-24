package vectorroute_test

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorroute"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type fakeEmbedder struct {
	fail bool
	calls int
}

type fakeVector []float64

func (v fakeVector) Dimension()int { return len(v) }
func (v fakeVector) Similarity(other ports.Vector)float64 {
	o,ok:=other.(fakeVector)
	if !ok || len(o)!=len(v) { return 0 }
	var dot,na,nb float64
	for i:=range v { dot+=v[i]*o[i];na+=v[i]*v[i];nb+=o[i]*o[i] }
	if na==0 || nb==0 { return 0 }
	return dot/(math.Sqrt(na)*math.Sqrt(nb))
}

func (e *fakeEmbedder) ID()string { return "fixture-embedding-v1" }
func (e *fakeEmbedder) Embed(_ context.Context,text string)(ports.Vector,error) {
	e.calls++
	if e.fail { return nil,errors.New("fake embedding failure") }
	vector:=make(fakeVector,4096)
	for _,token:=range strings.Fields(strings.ToLower(text)) {
		sum:=sha256.Sum256([]byte(token))
		index:=binary.BigEndian.Uint32(sum[:4])%uint32(len(vector))
		vector[index]++
	}
	var norm float64
	for _,value:=range vector { norm+=value*value }
	if norm>0 {
		norm=math.Sqrt(norm)
		for i:=range vector { vector[i]/=norm }
	}
	return vector,nil
}
func (e *fakeEmbedder) MarshalVector(value ports.Vector)([]byte,error) {
	vector,ok:=value.(fakeVector)
	if !ok { return nil,fmt.Errorf("unexpected vector type %T",value) }
	return json.Marshal(vector)
}
func (e *fakeEmbedder) UnmarshalVector(payload []byte)(ports.Vector,error) {
	var vector fakeVector
	if err:=json.Unmarshal(payload,&vector);err!=nil { return nil,err }
	return vector,nil
}

type fixture struct {
	store *sqlitecore.Store
	index *sqlitevector.Index
	adapter *vectorroute.Adapter
	service *coreapp.MemoryService
	embedder *fakeEmbedder
}

func openFixture(t *testing.T)fixture {
	t.Helper()
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"core-with-vectors.db")
	store,err:=sqlitecore.Open(ctx,path)
	if err!=nil { t.Fatalf("open Core SQLite: %v",err) }
	t.Cleanup(func(){_ = store.Close()})
	index,err:=sqlitevector.Open(ctx,path)
	if err!=nil { t.Fatalf("open SQLite Vector Index: %v",err) }
	t.Cleanup(func(){_ = index.Close()})
	embedder:=&fakeEmbedder{}
	adapter,err:=vectorroute.New(embedder,index,store)
	if err!=nil { t.Fatalf("create Vector Route: %v",err) }
	service:=coreapp.NewMemoryService(store,nil,adapter)
	return fixture{store:store,index:index,adapter:adapter,service:service,embedder:embedder}
}

func createMemory(t *testing.T,f fixture,key,content string,scope domain.Scope)domain.Memory {
	t.Helper()
	result,err:=f.service.Create(context.Background(),coreapp.CreateMemoryInput{
		Type:"fact",Content:content,Scope:scope,Importance:0.7,Confidence:0.95,
		IdempotencyKey:key,
	})
	if err!=nil { t.Fatalf("create memory: %v",err) }
	return result.Memory
}

func TestSQLiteVectorRouteIndexesAndSearchesWithScopeVisibility(t *testing.T) {
	f:=openFixture(t)
	ctx:=context.Background()
	projectScope:=domain.Scope{Type:domain.ScopeProject,ID:"project-vector"}
	otherScope:=domain.Scope{Type:domain.ScopeProject,ID:"project-other"}
	first:=createMemory(t,f,"vector-create-1","Hippora cognitive memory retrieval engine",projectScope)
	_ = createMemory(t,f,"vector-create-2","Hippora cognitive memory storage engine",projectScope)
	_ = createMemory(t,f,"vector-create-3","Hippora cognitive memory retrieval engine",otherScope)

	results,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"cognitive memory retrieval",VisibleScopes:[]domain.Scope{projectScope},Limit:10,
	})
	if err!=nil { t.Fatalf("vector search: %v",err) }
	if len(results)!=2 { t.Fatalf("vector search returned %d memories, want 2",len(results)) }
	if results[0].ID!=first.ID { t.Fatalf("top vector result = %q, want %q",results[0].ID,first.ID) }
	for _,memory:=range results {
		if memory.Scope!=projectScope { t.Fatalf("vector route leaked another Scope: %+v",memory.Scope) }
	}

	otherResults,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"cognitive memory retrieval",VisibleScopes:[]domain.Scope{otherScope},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(otherResults)!=1 || otherResults[0].Scope!=otherScope {
		t.Fatalf("other project results = %+v",otherResults)
	}
}

func TestVectorIndexTracksMemoryUpdateArchiveRestoreAndDelete(t *testing.T) {
	f:=openFixture(t)
	f.adapter.WithMinimumSimilarity(0.1)
	ctx:=context.Background()
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-lifecycle"}
	memory:=createMemory(t,f,"vector-lifecycle","nebula memory architecture",scope)

	updatedContent:="quasar storage architecture"
	_,err:=f.service.Update(ctx,memory.ID,coreapp.UpdateMemoryInput{
		Content:&updatedContent,IdempotencyKey:"vector-update",
	})
	if err!=nil { t.Fatalf("update and re-index Memory: %v",err) }
	oldHits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"nebula memory",VisibleScopes:[]domain.Scope{scope},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(oldHits)!=0 { t.Fatalf("old vector remained searchable after update: %+v",oldHits) }
	newHits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"quasar storage",VisibleScopes:[]domain.Scope{scope},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(newHits)!=1 || newHits[0].ID!=memory.ID { t.Fatalf("updated vector was not searchable: %+v",newHits) }

	archived,err:=f.service.Archive(ctx,memory.ID,"vector-archive")
	if err!=nil { t.Fatal(err) }
	if archived.Memory.Status!=domain.MemoryArchived { t.Fatal("Memory was not archived") }
	activeOnly,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"quasar storage",VisibleScopes:[]domain.Scope{scope},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(activeOnly)!=0 { t.Fatal("archived Memory appeared when IncludeArchived=false") }
	withArchived,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"quasar storage",VisibleScopes:[]domain.Scope{scope},IncludeArchived:true,Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(withArchived)!=1 { t.Fatalf("archived Memory missing from IncludeArchived results: %+v",withArchived) }

	restored,err:=f.service.Restore(ctx,memory.ID,"vector-restore")
	if err!=nil { t.Fatal(err) }
	if restored.Memory.Status!=domain.MemoryActive { t.Fatal("Memory was not restored") }
	if hits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{Query:"quasar storage",VisibleScopes:[]domain.Scope{scope},Limit:10});err!=nil || len(hits)!=1 {
		t.Fatalf("restored Memory vector missing: hits=%+v err=%v",hits,err)
	}

	if _,err:=f.service.Delete(ctx,memory.ID,"vector-delete");err!=nil { t.Fatalf("delete Memory and vector: %v",err) }
	if hits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{Query:"quasar storage",VisibleScopes:[]domain.Scope{scope},IncludeArchived:true,Limit:10});err!=nil || len(hits)!=0 {
		t.Fatalf("deleted Memory vector remained visible: hits=%+v err=%v",hits,err)
	}
}

func TestStaleVectorWriteCannotOverwriteNewerMemoryRevision(t *testing.T) {
	f:=openFixture(t)
	f.adapter.WithMinimumSimilarity(0.1)
	ctx:=context.Background()
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-concurrent-vector"}
	created:=createMemory(t,f,"vector-stale","original nebula statement",scope)
	oldSnapshot:=created

	newContent:="latest quasar statement"
	if _,err:=f.service.Update(ctx,created.ID,coreapp.UpdateMemoryInput{
		Content:&newContent,IdempotencyKey:"vector-new-revision",
	});err!=nil { t.Fatal(err) }

	// Simulate an old background embedding finishing after the new revision.
	if err:=f.adapter.IndexMemory(ctx,oldSnapshot);err!=nil { t.Fatalf("stale upsert should be harmless: %v",err) }
	oldHits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"original nebula",VisibleScopes:[]domain.Scope{scope},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(oldHits)!=0 { t.Fatalf("stale vector overwrote the current revision: %+v",oldHits) }
	newHits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"latest quasar",VisibleScopes:[]domain.Scope{scope},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(newHits)!=1 { t.Fatalf("current vector missing after stale write attempt: %+v",newHits) }
}

func TestVectorIndexFailureDoesNotRollbackMemoryAndRetryRepairsIndex(t *testing.T) {
	f:=openFixture(t)
	ctx:=context.Background()
	f.embedder.fail=true
	input:=coreapp.CreateMemoryInput{
		Type:"fact",Content:"retryable vector indexing failure",Scope:domain.Scope{Type:domain.ScopePersonal},
		Importance:0.5,Confidence:0.9,IdempotencyKey:"vector-failure-retry",
	}
	first,err:=f.service.Create(ctx,input)
	if err==nil { t.Fatal("expected post-commit Vector Index failure") }
	if first.Memory.ID=="" { t.Fatal("Create should return committed Memory alongside derived-index error") }

	// Canonical Memory and Operation are committed although vector indexing failed.
	_,loadErr:=f.store.GetMemory(ctx,first.Memory.ID)
	if loadErr!=nil { t.Fatalf("canonical Memory was rolled back: %v",loadErr) }
	f.embedder.fail=false
	replayed,err:=f.service.Create(ctx,input)
	if err!=nil { t.Fatalf("idempotent retry should repair vector index: %v",err) }
	if !replayed.Duplicate || replayed.Memory.ID!=first.Memory.ID {
		t.Fatalf("retry did not replay original Memory: %+v",replayed)
	}
	hits,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"retryable vector indexing failure",VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(hits)!=1 || hits[0].ID!=first.Memory.ID {
		t.Fatalf("retry did not rebuild the missing vector: %+v",hits)
	}
}

func TestRebuildBackfillsExistingMemoriesAndSkipsCurrentVectors(t *testing.T) {
	f:=openFixture(t)
	ctx:=context.Background()
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"project-vector-rebuild"}
	memories:=[]domain.Memory{
		{ID:"rebuild-01",Type:"fact",Content:"first historical memory",Scope:scope,Importance:0.7,Confidence:0.9,Status:domain.MemoryActive},
		{ID:"rebuild-02",Type:"fact",Content:"second historical memory",Scope:scope,Importance:0.7,Confidence:0.9,Status:domain.MemoryArchived},
		{ID:"rebuild-03",Type:"fact",Content:"third historical memory",Scope:scope,Importance:0.7,Confidence:0.9,Status:domain.MemoryActive},
		{ID:"rebuild-deleted",Type:"fact",Content:"deleted historical memory",Scope:scope,Importance:0.7,Confidence:0.9,Status:domain.MemoryActive},
	}
	for _,memory:=range memories {
		if err:=f.store.CreateMemory(ctx,memory);err!=nil { t.Fatalf("seed historical Memory %s: %v",memory.ID,err) }
	}
	deleted,err:=f.store.GetMemory(ctx,"rebuild-deleted")
	if err!=nil { t.Fatal(err) }
	deleted.Status=domain.MemoryDeleted
	deletedAt:=time.Now().UTC()
	deleted.DeletedAt=&deletedAt
	if err:=f.store.UpdateMemory(ctx,deleted);err!=nil { t.Fatal(err) }

	first,err:=f.adapter.Rebuild(ctx,2)
	if err!=nil { t.Fatalf("first vector rebuild: %v",err) }
	if first.Scanned!=3 || first.Indexed!=3 || first.SkippedCurrentOrStale!=0 {
		t.Fatalf("unexpected first rebuild result: %+v",first)
	}
	if f.embedder.calls!=3 { t.Fatalf("embedding calls after first rebuild = %d, want 3",f.embedder.calls) }

	second,err:=f.adapter.Rebuild(ctx,2)
	if err!=nil { t.Fatalf("second vector rebuild: %v",err) }
	if second.Scanned!=3 || second.Indexed!=0 || second.SkippedCurrentOrStale!=3 {
		t.Fatalf("unexpected idempotent rebuild result: %+v",second)
	}
	if f.embedder.calls!=3 { t.Fatalf("idempotent rebuild re-embedded current memories: calls=%d",f.embedder.calls) }

	results,err:=f.adapter.Search(ctx,domain.MemorySearchRequest{
		Query:"historical memory",VisibleScopes:[]domain.Scope{scope},IncludeArchived:true,Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(results)!=3 { t.Fatalf("rebuilt vector search results = %d, want 3",len(results)) }
}
