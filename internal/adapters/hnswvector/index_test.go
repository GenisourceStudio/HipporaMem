package hnswvector_test

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hippora/internal/adapters/hnswvector"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorroute"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

const fixtureDim=48
type fixtureVector []float32
func(v fixtureVector)Dimension()int{return len(v)}
func(v fixtureVector)Float32Values()[]float32{return append([]float32(nil),v...)}
func(v fixtureVector)Similarity(other ports.Vector)float64{
	o,ok:=other.(fixtureVector);if !ok||len(o)!=len(v){return 0}
	var dot,a,b float64
	for i:=range v{dot+=float64(v[i])*float64(o[i]);a+=float64(v[i])*float64(v[i]);b+=float64(o[i])*float64(o[i])}
	if a==0||b==0{return 0};return dot/(math.Sqrt(a)*math.Sqrt(b))
}
type fixtureEmbedder struct{calls atomic.Int64}
func(*fixtureEmbedder)ID()string{return "hnsw-fixture-v1"}
func(e *fixtureEmbedder)Embed(_ context.Context,input string)(ports.Vector,error){
	e.calls.Add(1);v:=make(fixtureVector,fixtureDim)
	for _,token:=range strings.Fields(strings.ToLower(input)){h:=sha256.Sum256([]byte(token));v[binary.BigEndian.Uint32(h[:4])%uint32(len(v))]++}
	return normalize(v),nil
}
func(*fixtureEmbedder)MarshalVector(v ports.Vector)([]byte,error){x,ok:=v.(fixtureVector);if !ok{return nil,fmt.Errorf("unexpected vector %T",v)};return json.Marshal(x)}
func(*fixtureEmbedder)UnmarshalVector(data []byte)(ports.Vector,error){var v fixtureVector;if err:=json.Unmarshal(data,&v);err!=nil{return nil,err};if len(v)==0{return nil,fmt.Errorf("empty vector")};return v,nil}
func normalize(v fixtureVector)fixtureVector{var n float64;for _,x:=range v{n+=float64(x)*float64(x)};if n==0{v[0]=1;return v};n=math.Sqrt(n);for i:=range v{v[i]=float32(float64(v[i])/n)};return v}

type fixture struct{store *sqlitecore.Store;base *sqlitevector.Index;embedder *fixtureEmbedder;route *vectorroute.Adapter;memories *coreapp.MemoryService}
func openFixture(t *testing.T)fixture{
	t.Helper();ctx:=context.Background();path:=filepath.Join(t.TempDir(),"hnsw.db")
	store,err:=sqlitecore.Open(ctx,path);if err!=nil{t.Fatal(err)}
	base,err:=sqlitevector.Open(ctx,path);if err!=nil{_=store.Close();t.Fatal(err)}
	embedder:=&fixtureEmbedder{}
	ann,err:=hnswvector.Open(ctx,base,base,embedder,hnswvector.Options{});if err!=nil{_=base.Close();_=store.Close();t.Fatal(err)}
	route,err:=vectorroute.New(embedder,ann,store);if err!=nil{t.Fatal(err)}
	memories:=coreapp.NewMemoryService(store,nil,route)
	t.Cleanup(func(){_=base.Close();_=store.Close()})
	return fixture{store:store,base:base,embedder:embedder,route:route,memories:memories}
}
func create(t *testing.T,f fixture,key,content string,scope domain.Scope)domain.Memory{
	t.Helper();res,err:=f.memories.Create(context.Background(),coreapp.CreateMemoryInput{Type:"fact",Content:content,Scope:scope,Importance:.7,Confidence:.95,IdempotencyKey:key})
	if err!=nil{t.Fatal(err)};return res.Memory
}

func TestHNSWRouteScopeLifecycleDeleteAndRebuild(t *testing.T){
	f:=openFixture(t);ctx:=context.Background()
	visible:=domain.Scope{Type:domain.ScopeProject,ID:"visible"};hidden:=domain.Scope{Type:domain.ScopeProject,ID:"hidden"}
	active:=create(t,f,"active","alpha project memory architecture",visible)
	_=create(t,f,"hidden","alpha project memory architecture",hidden)
	archived:=create(t,f,"archived","alpha archived architecture note",visible)
	if _,err:=f.memories.Archive(ctx,archived.ID,"archive");err!=nil{t.Fatal(err)}
	hits,err:=f.route.Search(ctx,domain.MemorySearchRequest{Query:"alpha project memory architecture",VisibleScopes:[]domain.Scope{visible},Limit:10})
	if err!=nil||len(hits)!=1||hits[0].ID!=active.ID{t.Fatalf("active scope search: %+v %v",hits,err)}
	hits,err=f.route.Search(ctx,domain.MemorySearchRequest{Query:"alpha project memory architecture",VisibleScopes:[]domain.Scope{visible},IncludeArchived:true,Limit:10})
	if err!=nil||len(hits)!=2{t.Fatalf("archived search: %+v %v",hits,err)}
	if _,err:=f.memories.Delete(ctx,active.ID,"delete");err!=nil{t.Fatal(err)}
	hits,err=f.route.Search(ctx,domain.MemorySearchRequest{Query:"alpha project memory architecture",VisibleScopes:[]domain.Scope{visible},IncludeArchived:true,Limit:10})
	if err!=nil||len(hits)!=1||hits[0].ID!=archived.ID{t.Fatalf("after delete: %+v %v",hits,err)}
	calls:=f.embedder.calls.Load()
	ann,err:=hnswvector.Open(ctx,f.base,f.base,f.embedder,hnswvector.Options{});if err!=nil{t.Fatal(err)}
	if f.embedder.calls.Load()!=calls{t.Fatal("rebuilding HNSW must not call Embed")}
	reopened,err:=vectorroute.New(f.embedder,ann,f.store);if err!=nil{t.Fatal(err)}
	hits,err=reopened.Search(ctx,domain.MemorySearchRequest{Query:"alpha project memory architecture",VisibleScopes:[]domain.Scope{visible},IncludeArchived:true,Limit:10})
	if err!=nil||len(hits)!=1||hits[0].ID!=archived.ID{t.Fatalf("reopened search: %+v %v",hits,err)}
}

func TestHNSWRejectsStaleRevisionReplay(t *testing.T){
	f:=openFixture(t);ctx:=context.Background();scope:=domain.Scope{Type:domain.ScopeProject,ID:"revision"}
	old:=create(t,f,"create","original nebula project fact",scope)
	text:="replacement quasar project fact"
	updated,err:=f.memories.Update(ctx,old.ID,coreapp.UpdateMemoryInput{Content:&text,IdempotencyKey:"update"});if err!=nil{t.Fatal(err)}
	if err:=f.route.IndexMemory(ctx,old);err!=nil{t.Fatal(err)}
	hits,err:=f.route.Search(ctx,domain.MemorySearchRequest{Query:"replacement quasar project fact",VisibleScopes:[]domain.Scope{scope},Limit:10})
	if err!=nil||len(hits)!=1||hits[0].ID!=updated.Memory.ID{t.Fatalf("new revision missing: %+v %v",hits,err)}
}

func TestHNSWRecallAtTenAgainstExactCosine(t *testing.T){
	ctx:=context.Background();path:=filepath.Join(t.TempDir(),"recall.db")
	store,err:=sqlitecore.Open(ctx,path);if err!=nil{t.Fatal(err)};defer store.Close()
	base,err:=sqlitevector.Open(ctx,path);if err!=nil{t.Fatal(err)};defer base.Close()
	const count=900;scope:=domain.Scope{Type:domain.ScopeProject,ID:"recall"};embedder:=&fixtureEmbedder{}
	rng:=rand.New(rand.NewSource(20261212));vectors:=make([]fixtureVector,count);memories:=make([]domain.Memory,count)
	created:=time.Date(2026,12,12,0,0,0,0,time.UTC)
	for i:=0;i<count;i++{v:=make(fixtureVector,fixtureDim);for d:=range v{v[d]=float32(rng.NormFloat64())};vectors[i]=normalize(v);memories[i]=domain.Memory{ID:domain.MemoryID(fmt.Sprintf("recall-%04d",i)),Type:"fact",Content:fmt.Sprintf("fixture %d",i),Scope:scope,Importance:.7,Confidence:.95,Status:domain.MemoryActive,CreatedAt:created,UpdatedAt:created}}
	if err:=store.WithinTransaction(ctx,func(tx ports.Transaction)error{for _,m:=range memories{if err:=tx.Memories().CreateMemory(ctx,m);err!=nil{return err}};return nil});err!=nil{t.Fatal(err)}
	for i,m:=range memories{payload,err:=embedder.MarshalVector(vectors[i]);if err!=nil{t.Fatal(err)};ok,err:=base.PutIfCurrent(ctx,m,embedder.ID(),payload);if err!=nil||!ok{t.Fatalf("persist vector %d: %v %v",i,ok,err)}}
	ann,err:=hnswvector.Open(ctx,base,base,embedder,hnswvector.Options{M:16,LevelProbability:.25,EfSearch:256});if err!=nil{t.Fatal(err)}
	const k=10;hitsTotal:=0
	for qn:=0;qn<12;qn++{query:=append(fixtureVector(nil),vectors[(qn*71)%count]...);for d:=range query{query[d]+=float32(rng.NormFloat64()*.015)};query=normalize(query)
		type scored struct{id domain.MemoryID;score float64};exact:=make([]scored,count)
		for i,v:=range vectors{exact[i]=scored{memories[i].ID,query.Similarity(v)}}
		sort.Slice(exact,func(i,j int)bool{if exact[i].score!=exact[j].score{return exact[i].score>exact[j].score};return exact[i].id<exact[j].id})
		relevant:=map[domain.MemoryID]bool{};for _,item:=range exact[:k]{relevant[item.id]=true}
		hits,err:=ann.SearchNearest(ctx,embedder.ID(),query,[]domain.Scope{scope},false,k);if err!=nil{t.Fatal(err)}
		for _,hit:=range hits{if relevant[hit.MemoryID]{hitsTotal++}}
	}
	recall:=float64(hitsTotal)/float64(12*k);if recall<.95{t.Fatalf("Recall@10=%.4f, want >=.95",recall)}
}
