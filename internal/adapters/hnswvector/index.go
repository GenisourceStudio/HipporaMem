package hnswvector

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/hnsw"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type Options struct { M int; LevelProbability float64; EfSearch int }
type partitionKey struct { scopeType domain.ScopeType; scopeID string; status domain.MemoryStatus }
type graphPartition struct { graph *hnsw.Graph[string] }
type nodeLocation struct { partition partitionKey; updatedAt string }

type Index struct {
	base ports.VectorIndex
	embedder ports.VectorEmbedder
	modelID string
	options Options
	mu sync.RWMutex
	graphs map[partitionKey]*graphPartition
	locations map[domain.MemoryID]nodeLocation
	dimension int
}

func Open(ctx context.Context,base ports.VectorIndex,snapshots ports.VectorIndexSnapshot,embedder ports.VectorEmbedder,options Options)(*Index,error) {
	if base==nil||snapshots==nil||embedder==nil { return nil,errors.New("base Vector Index, snapshots, and Embedder are required") }
	modelID:=strings.TrimSpace(embedder.ID())
	if modelID=="" { return nil,errors.New("embedding model ID is required") }
	if options.M==0 { options.M=16 }
	if options.M<2||options.M>128 { return nil,errors.New("HNSW M must be within [2,128]") }
	if options.LevelProbability==0 { options.LevelProbability=0.25 }
	if options.LevelProbability<=0||options.LevelProbability>=1 { return nil,errors.New("HNSW LevelProbability must be within (0,1)") }
	if options.EfSearch==0 { options.EfSearch=128 }
	if options.EfSearch<1||options.EfSearch>10000 { return nil,errors.New("HNSW EfSearch must be within [1,10000]") }
	rows,err:=snapshots.ListCurrentVectorsByModel(ctx,modelID)
	if err!=nil { return nil,fmt.Errorf("load persisted vectors for HNSW: %w",err) }
	ix:=&Index{base:base,embedder:embedder,modelID:modelID,options:options,graphs:make(map[partitionKey]*graphPartition),locations:make(map[domain.MemoryID]nodeLocation,len(rows))}
	for _,row:=range rows {
		if err:=ctx.Err();err!=nil { return nil,err }
		if row.MemoryID==""||row.MemoryUpdatedAt=="" { return nil,errors.New("vector snapshot is missing Memory ID or revision") }
		if row.Status!=domain.MemoryActive&&row.Status!=domain.MemoryArchived { return nil,fmt.Errorf("snapshot %s has invalid status %q",row.MemoryID,row.Status) }
		if err:=row.Scope.Validate();err!=nil { return nil,fmt.Errorf("snapshot %s has invalid Scope: %w",row.MemoryID,err) }
		vector,err:=embedder.UnmarshalVector(row.Payload)
		if err!=nil { return nil,fmt.Errorf("decode vector %s: %w",row.MemoryID,err) }
		values,err:=denseValues(vector)
		if err!=nil { return nil,fmt.Errorf("prepare vector %s: %w",row.MemoryID,err) }
		if ix.dimension==0 { ix.dimension=len(values) } else if ix.dimension!=len(values) { return nil,fmt.Errorf("model %q contains inconsistent dimensions %d and %d",modelID,ix.dimension,len(values)) }
		if _,exists:=ix.locations[row.MemoryID];exists { return nil,fmt.Errorf("duplicate vector snapshot %s",row.MemoryID) }
		ix.addLocked(row.MemoryID,makeKey(row.Scope,row.Status),row.MemoryUpdatedAt,values)
	}
	return ix,nil
}

func denseValues(vector ports.Vector)([]float32,error) {
	dense,ok:=vector.(ports.Float32Vector)
	if !ok { return nil,fmt.Errorf("Vector type %T has no float32 view",vector) }
	values:=append([]float32(nil),dense.Float32Values()...)
	if len(values)==0 { return nil,errors.New("Vector has no coordinates") }
	var norm float64
	for _,value:=range values {
		if math.IsNaN(float64(value))||math.IsInf(float64(value),0) { return nil,errors.New("Vector contains non-finite coordinate") }
		norm+=float64(value)*float64(value)
	}
	if norm==0 { return nil,errors.New("zero Vector cannot be indexed") }
	return values,nil
}

func makeKey(scope domain.Scope,status domain.MemoryStatus)partitionKey {
	return partitionKey{scopeType:scope.Type,scopeID:scope.ID,status:status}
}

func (ix *Index) graphFor(key partitionKey)*graphPartition {
	if value:=ix.graphs[key];value!=nil { return value }
	seedSource:=fmt.Sprintf("%s\x00%s\x00%s\x00%s",ix.modelID,key.scopeType,key.scopeID,key.status)
	digest:=sha256.Sum256([]byte(seedSource))
	graph:=hnsw.NewGraph[string]()
	graph.Distance=hnsw.CosineDistance
	graph.M=ix.options.M
	graph.Ml=ix.options.LevelProbability
	graph.EfSearch=ix.options.EfSearch
	graph.Rng=rand.New(rand.NewSource(int64(binary.LittleEndian.Uint64(digest[:8]))))
	value:=&graphPartition{graph:graph}
	ix.graphs[key]=value
	return value
}

func (ix *Index) addLocked(id domain.MemoryID,key partitionKey,updatedAt string,vector []float32) {
	if previous,ok:=ix.locations[id];ok {
		if old:=ix.graphs[previous.partition];old!=nil { old.graph.Delete(string(id)) }
		delete(ix.locations,id)
	}
	graph:=ix.graphFor(key)
	graph.graph.Add(hnsw.MakeNode(string(id),append([]float32(nil),vector...)))
	ix.locations[id]=nodeLocation{partition:key,updatedAt:updatedAt}
}

func (ix *Index) HasCurrent(ctx context.Context,id domain.MemoryID,modelID string,updatedAt time.Time)(bool,error) {
	if ix==nil||ix.base==nil { return false,errors.New("HNSW Index is not configured") }
	return ix.base.HasCurrent(ctx,id,modelID,updatedAt)
}

func (ix *Index) PutIfCurrent(ctx context.Context,memory domain.Memory,modelID string,payload []byte)(bool,error) {
	if ix==nil||ix.base==nil||ix.embedder==nil { return false,errors.New("HNSW Index is not configured") }
	if strings.TrimSpace(modelID)=="" { return false,errors.New("embedding model ID is required") }
	if modelID!=ix.modelID|| (memory.Status!=domain.MemoryActive&&memory.Status!=domain.MemoryArchived) {
		return ix.base.PutIfCurrent(ctx,memory,modelID,payload)
	}
	vector,err:=ix.embedder.UnmarshalVector(payload)
	if err!=nil { return false,fmt.Errorf("decode HNSW write vector: %w",err) }
	values,err:=denseValues(vector)
	if err!=nil { return false,fmt.Errorf("prepare HNSW write vector: %w",err) }
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if err:=ctx.Err();err!=nil { return false,err }
	if ix.dimension!=0&&ix.dimension!=len(values) { return false,fmt.Errorf("HNSW dimension mismatch: index=%d write=%d",ix.dimension,len(values)) }
	indexed,err:=ix.base.PutIfCurrent(ctx,memory,modelID,payload)
	if err!=nil||!indexed { return indexed,err }
	if ix.dimension==0 { ix.dimension=len(values) }
	ix.addLocked(memory.ID,makeKey(memory.Scope,memory.Status),memory.UpdatedAt.UTC().Format(time.RFC3339Nano),values)
	return true,nil
}

func (ix *Index) DeleteMemory(ctx context.Context,id domain.MemoryID)error {
	if ix==nil||ix.base==nil { return errors.New("HNSW Index is not configured") }
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if err:=ix.base.DeleteMemory(ctx,id);err!=nil { return err }
	if previous,ok:=ix.locations[id];ok {
		if graph:=ix.graphs[previous.partition];graph!=nil { graph.graph.Delete(string(id)) }
		delete(ix.locations,id)
	}
	return nil
}

func (ix *Index) ListVectors(ctx context.Context,modelID string,scopes []domain.Scope,includeArchived bool)([]ports.StoredVector,error) {
	if ix==nil||ix.base==nil { return nil,errors.New("HNSW Index is not configured") }
	return ix.base.ListVectors(ctx,modelID,scopes,includeArchived)
}

func (ix *Index) SearchNearest(ctx context.Context,modelID string,query ports.Vector,scopes []domain.Scope,includeArchived bool,limit int)([]ports.VectorSearchHit,error) {
	if ix==nil { return nil,errors.New("HNSW Index is not configured") }
	if modelID!=ix.modelID { return nil,fmt.Errorf("HNSW model namespace mismatch: configured=%q requested=%q",ix.modelID,modelID) }
	if len(scopes)==0 { return []ports.VectorSearchHit{},nil }
	queryValues,err:=denseValues(query)
	if err!=nil { return nil,fmt.Errorf("prepare HNSW query: %w",err) }
	for _,scope:=range scopes { if err:=scope.Validate();err!=nil { return nil,fmt.Errorf("invalid Scope: %w",err) } }
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	if ix.dimension!=0&&ix.dimension!=len(queryValues) { return nil,fmt.Errorf("HNSW query dimension mismatch: index=%d query=%d",ix.dimension,len(queryValues)) }
	uniqueScopes:=make(map[domain.Scope]struct{},len(scopes))
	for _,scope:=range scopes { uniqueScopes[scope]=struct{}{} }
	byID:=make(map[domain.MemoryID]ports.VectorSearchHit)
	for scope:=range uniqueScopes {
		statuses:=[]domain.MemoryStatus{domain.MemoryActive}
		if includeArchived { statuses=append(statuses,domain.MemoryArchived) }
		for _,status:=range statuses {
			if err:=ctx.Err();err!=nil { return nil,err }
			part:=ix.graphs[makeKey(scope,status)]
			if part==nil||part.graph.Len()==0 { continue }
			k:=limit
			if k<=0||k>part.graph.Len() { k=part.graph.Len() }
			for _,candidate:=range part.graph.SearchWithDistance(queryValues,k) {
				id:=domain.MemoryID(candidate.Key)
				location,ok:=ix.locations[id]
				if !ok { continue }
				score:=1-float64(candidate.Distance)
				if math.IsNaN(score)||math.IsInf(score,0) { continue }
				hit:=ports.VectorSearchHit{MemoryID:id,Similarity:score,MemoryUpdatedAt:location.updatedAt}
				if old,exists:=byID[id];!exists||hit.Similarity>old.Similarity { byID[id]=hit }
			}
		}
	}
	out:=make([]ports.VectorSearchHit,0,len(byID))
	for _,hit:=range byID { out=append(out,hit) }
	sort.Slice(out,func(i,j int)bool {
		if out[i].Similarity!=out[j].Similarity { return out[i].Similarity>out[j].Similarity }
		return out[i].MemoryID<out[j].MemoryID
	})
	if limit>0&&len(out)>limit { out=out[:limit] }
	return out,nil
}

var _ ports.VectorIndex = (*Index)(nil)
var _ ports.ApproximateVectorIndex = (*Index)(nil)
