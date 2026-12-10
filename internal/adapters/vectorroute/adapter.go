// Package vectorroute bridges the Core Embedding, VectorIndex, and Memory
// Search Route ports. It contains no provider- or database-specific code.
package vectorroute

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type Adapter struct {
	embedder ports.VectorEmbedder
	index ports.VectorIndex
	memories ports.CoreStorage
	minSimilarity float64
}

func New(
	embedder ports.VectorEmbedder,
	index ports.VectorIndex,
	memories ports.CoreStorage,
)(*Adapter,error) {
	if embedder==nil { return nil,errors.New("Vector Embedder is required") }
	if index==nil { return nil,errors.New("Vector Index is required") }
	if memories==nil { return nil,errors.New("Core Storage is required") }
	if strings.TrimSpace(embedder.ID())=="" { return nil,errors.New("Vector Embedder ID is required") }
	return &Adapter{embedder:embedder,index:index,memories:memories,minSimilarity:-1},nil
}

func (a *Adapter) WithMinimumSimilarity(value float64)*Adapter {
	if value>=-1 && value<=1 { a.minSimilarity=value }
	return a
}

func (a *Adapter) Name()string { return "vector" }

// IndexMemory writes a rebuildable vector only after Core has committed the
// canonical Memory. The SQLite Vector Index verifies UpdatedAt again at write
// time so an older concurrent embedding cannot overwrite a newer revision.
func (a *Adapter) IndexMemory(ctx context.Context,memory domain.Memory)error {
	if a==nil || a.embedder==nil || a.index==nil { return errors.New("Vector adapter is not configured") }
	if memory.Status==domain.MemoryDeleted { return a.DeleteMemory(ctx,memory.ID) }
	if memory.Status!=domain.MemoryActive && memory.Status!=domain.MemoryArchived { return nil }
	if strings.TrimSpace(memory.Content)=="" { return errors.New("cannot embed an empty Memory") }

	vector,err:=a.embedder.Embed(ctx,memory.Content)
	if err!=nil { return fmt.Errorf("embed Memory %s: %w",memory.ID,err) }
	if vector==nil { return fmt.Errorf("Embedder returned a nil vector for Memory %s",memory.ID) }
	payload,err:=a.embedder.MarshalVector(vector)
	if err!=nil { return fmt.Errorf("serialize vector for Memory %s: %w",memory.ID,err) }
	if len(payload)==0 { return fmt.Errorf("Embedder returned an empty vector payload for Memory %s",memory.ID) }
	_,err=a.index.PutIfCurrent(ctx,memory,a.embedder.ID(),payload)
	if err!=nil { return fmt.Errorf("persist vector for Memory %s: %w",memory.ID,err) }
	return nil
}

func (a *Adapter) DeleteMemory(ctx context.Context,id domain.MemoryID)error {
	if a==nil || a.index==nil { return errors.New("Vector adapter is not configured") }
	return a.index.DeleteMemory(ctx,id)
}

// Search embeds the query, performs exact index recall, then reloads canonical
// Memory rows and rechecks revision, Scope, and lifecycle before returning.
// Core's RRF layer subsequently rechecks those constraints once more.
func (a *Adapter) Search(ctx context.Context,request domain.MemorySearchRequest)([]domain.Memory,error) {
	if a==nil || a.embedder==nil || a.index==nil || a.memories==nil {
		return nil,errors.New("Vector adapter is not configured")
	}
	if strings.TrimSpace(request.Query)=="" || len(request.VisibleScopes)==0 {
		return []domain.Memory{},nil
	}
	query,err:=a.embedder.Embed(ctx,request.Query)
	if err!=nil { return nil,fmt.Errorf("embed vector search query: %w",err) }
	if query==nil { return nil,errors.New("Embedder returned a nil query vector") }
	vectors,err:=a.index.ListVectors(ctx,a.embedder.ID(),request.VisibleScopes,request.IncludeArchived)
	if err!=nil { return nil,fmt.Errorf("list candidate vectors: %w",err) }

	type scored struct {
		id domain.MemoryID
		score float64
		updatedAt string
	}
	results:=make([]scored,0,len(vectors))
	seen:=make(map[domain.MemoryID]bool,len(vectors))
	for _,stored:=range vectors {
		if seen[stored.MemoryID] { continue }
		seen[stored.MemoryID]=true
		vector,err:=a.embedder.UnmarshalVector(stored.Payload)
		if err!=nil { return nil,fmt.Errorf("decode vector for Memory %s: %w",stored.MemoryID,err) }
		if vector==nil { return nil,fmt.Errorf("stored vector for Memory %s decoded to nil",stored.MemoryID) }
		if queryDim,ok:=query.(ports.DimensionalVector);ok {
			if storedDim,ok:=vector.(ports.DimensionalVector);ok && storedDim.Dimension()!=queryDim.Dimension() {
				return nil,fmt.Errorf("vector dimension mismatch for Memory %s: stored=%d query=%d",stored.MemoryID,storedDim.Dimension(),queryDim.Dimension())
			}
		}
		score:=query.Similarity(vector)
		if math.IsNaN(score) || math.IsInf(score,0) { continue }
		if score<a.minSimilarity { continue }
		results=append(results,scored{id:stored.MemoryID,score:score,updatedAt:stored.MemoryUpdatedAt})
	}
	sort.Slice(results,func(i,j int)bool{
		if results[i].score!=results[j].score { return results[i].score>results[j].score }
		return results[i].id<results[j].id
	})
	if request.Limit>0 && len(results)>request.Limit { results=results[:request.Limit] }

	out:=make([]domain.Memory,0,len(results))
	for _,hit:=range results {
		memory,err:=a.memories.GetMemory(ctx,hit.id)
		if err!=nil {
			if errors.Is(err,ports.ErrNotFound) { continue }
			return nil,fmt.Errorf("load vector-hit Memory %s: %w",hit.id,err)
		}
		if formatMemoryTime(memory.UpdatedAt)!=hit.updatedAt { continue }
		if !memoryVisible(memory,request.VisibleScopes) || !memorySearchable(memory,request.IncludeArchived) { continue }
		out=append(out,memory)
	}
	return out,nil
}

func memoryVisible(memory domain.Memory,scopes []domain.Scope)bool {
	for _,scope:=range scopes {
		if memory.Scope.Type==scope.Type && memory.Scope.ID==scope.ID { return true }
	}
	return false
}

func memorySearchable(memory domain.Memory,includeArchived bool)bool {
	if memory.Status==domain.MemoryActive { return true }
	return includeArchived && memory.Status==domain.MemoryArchived
}

func formatMemoryTime(value time.Time)string { return value.UTC().Format(time.RFC3339Nano) }

var _ ports.MemoryVectorIndexer = (*Adapter)(nil)
var _ ports.MemorySearchRoute = (*Adapter)(nil)
