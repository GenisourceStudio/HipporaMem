package vectorroute_test

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/hnswvector"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

const annBenchmarkDimension = 128

type annBenchmarkEmbedder struct{}

type annBenchmarkVector []float64

func (annBenchmarkEmbedder) ID() string {
	return "ann-baseline-fixture-v1"
}

func (e annBenchmarkEmbedder) Embed(_ context.Context, value string) (ports.Vector, error) {
	vector := make(annBenchmarkVector, annBenchmarkDimension)
	for _, token := range strings.Fields(strings.ToLower(value)) {
		sum := sha256.Sum256([]byte(token))
		index := binary.BigEndian.Uint32(sum[:4]) % uint32(len(vector))
		vector[index]++
	}
	var norm float64
	for _, value := range vector {
		norm += value * value
	}
	if norm == 0 {
		vector[0] = 1
		return vector, nil
	}
	norm = math.Sqrt(norm)
	for index := range vector {
		vector[index] /= norm
	}
	return vector, nil
}

func (annBenchmarkEmbedder) MarshalVector(value ports.Vector) ([]byte, error) {
	vector, ok := value.(annBenchmarkVector)
	if !ok {
		return nil, fmt.Errorf("unexpected benchmark vector type %T", value)
	}
	return json.Marshal(vector)
}

func (annBenchmarkEmbedder) UnmarshalVector(payload []byte) (ports.Vector, error) {
	var vector annBenchmarkVector
	if err := json.Unmarshal(payload, &vector); err != nil {
		return nil, err
	}
	if len(vector) != annBenchmarkDimension {
		return nil, fmt.Errorf("benchmark vector dimension %d, want %d", len(vector), annBenchmarkDimension)
	}
	return vector, nil
}

func (v annBenchmarkVector) Similarity(other ports.Vector) float64 {
	candidate, ok := other.(annBenchmarkVector)
	if !ok || len(candidate) != len(v) {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for index := range v {
		dot += v[index] * candidate[index]
		leftNorm += v[index] * v[index]
		rightNorm += candidate[index] * candidate[index]
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
}

func (v annBenchmarkVector) Dimension() int {
	return len(v)
}

func (v annBenchmarkVector) Float32Values() []float32 {
	values:=make([]float32,len(v))
	for i,value:=range v { values[i]=float32(value) }
	return values
}

// BenchmarkSQLiteVectorRouteExactSearch measures the existing exact-search
// baseline after setup has populated the canonical Core store and derived
// SQLite vector index. The deterministic 128-dimensional fixture avoids
// network/model variance; this is a storage-and-ranking baseline, not a
// semantic-quality benchmark for a production embedding model.
func BenchmarkSQLiteVectorRouteExactSearch(b *testing.B) {
	for _, memoryCount := range []int{1000, 5000, 10000} {
		b.Run(fmt.Sprintf("memories=%d", memoryCount), func(b *testing.B) {
			ctx := context.Background()
			databasePath := filepath.Join(b.TempDir(), "vector-ann-baseline.db")
			store, err := sqlitecore.Open(ctx, databasePath)
			if err != nil {
				b.Fatalf("open Core SQLite: %v", err)
			}
			index, err := sqlitevector.Open(ctx, databasePath)
			if err != nil {
				_ = store.Close()
				b.Fatalf("open SQLite Vector Index: %v", err)
			}
			b.Cleanup(func() {
				if err := index.Close(); err != nil {
					b.Errorf("close SQLite Vector Index: %v", err)
				}
				if err := store.Close(); err != nil {
					b.Errorf("close Core SQLite: %v", err)
				}
			})

			embedder := annBenchmarkEmbedder{}
			scope := domain.Scope{Type: domain.ScopeProject, ID: "ann-baseline-project"}
			createdAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
			memories := make([]domain.Memory, memoryCount)
			err = store.WithinTransaction(ctx, func(tx ports.Transaction) error {
				for number := 0; number < memoryCount; number++ {
					memory := domain.Memory{
						ID:         domain.MemoryID(fmt.Sprintf("ann-baseline-%08d", number)),
						Type:       "fact",
						Content:    fmt.Sprintf("Hippora memory retrieval benchmark record number %d about cognitive systems", number),
						Scope:      scope,
						Importance: 0.7,
						Confidence: 0.95,
						Status:     domain.MemoryActive,
						CreatedAt: createdAt,
						UpdatedAt: createdAt,
					}
					if err := tx.Memories().CreateMemory(ctx, memory); err != nil {
						return fmt.Errorf("create benchmark Memory %d: %w", number, err)
					}
					memories[number] = memory
				}
				return nil
			})
			if err != nil {
				b.Fatalf("seed canonical Core Memories: %v", err)
			}

			for _, memory := range memories {
				vector, err := embedder.Embed(ctx, memory.Content)
				if err != nil {
					b.Fatalf("embed benchmark Memory %s: %v", memory.ID, err)
				}
				payload, err := embedder.MarshalVector(vector)
				if err != nil {
					b.Fatalf("serialize benchmark Memory %s: %v", memory.ID, err)
				}
				indexed, err := index.PutIfCurrent(ctx, memory, embedder.ID(), payload)
				if err != nil {
					b.Fatalf("index benchmark Memory %s: %v", memory.ID, err)
				}
				if !indexed {
					b.Fatalf("benchmark Memory %s was not indexed", memory.ID)
				}
			}

			route, err := vectorroute.New(embedder, index, store)
			if err != nil {
				b.Fatalf("create exact Vector Route: %v", err)
			}
			request := domain.MemorySearchRequest{
				Query:         "Hippora cognitive memory retrieval benchmark",
				VisibleScopes: []domain.Scope{scope},
				Limit:         10,
			}

			b.ReportAllocs()
			b.ReportMetric(float64(memoryCount), "vectors/op")
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := route.Search(ctx, request); err != nil {
					b.Fatalf("exact vector search: %v", err)
				}
			}
		})
	}
}

func BenchmarkHNSWVectorRouteSearch(b *testing.B) {
	for _,count:=range []int{1000,5000,10000} {
		b.Run(fmt.Sprintf("memories=%d",count),func(b *testing.B){
			ctx:=context.Background();path:=filepath.Join(b.TempDir(),"hnsw-benchmark.db")
			store,err:=sqlitecore.Open(ctx,path);if err!=nil{b.Fatal(err)}
			base,err:=sqlitevector.Open(ctx,path);if err!=nil{_=store.Close();b.Fatal(err)}
			b.Cleanup(func(){_=base.Close();_=store.Close()})
			embedder:=annBenchmarkEmbedder{};scope:=domain.Scope{Type:domain.ScopeProject,ID:"ann-baseline-project"}
			created:=time.Date(2026,1,1,0,0,0,0,time.UTC);memories:=make([]domain.Memory,count)
			err=store.WithinTransaction(ctx,func(tx ports.Transaction)error{for i:=0;i<count;i++{m:=domain.Memory{ID:domain.MemoryID(fmt.Sprintf("ann-baseline-%08d",i)),Type:"fact",Content:fmt.Sprintf("Hippora memory retrieval benchmark record number %d about cognitive systems",i),Scope:scope,Importance:.7,Confidence:.95,Status:domain.MemoryActive,CreatedAt:created,UpdatedAt:created};if err:=tx.Memories().CreateMemory(ctx,m);err!=nil{return err};memories[i]=m};return nil});if err!=nil{b.Fatal(err)}
			for _,m:=range memories{v,err:=embedder.Embed(ctx,m.Content);if err!=nil{b.Fatal(err)};payload,err:=embedder.MarshalVector(v);if err!=nil{b.Fatal(err)};ok,err:=base.PutIfCurrent(ctx,m,embedder.ID(),payload);if err!=nil||!ok{b.Fatalf("persist %s: %v %v",m.ID,ok,err)}}
			ann,err:=hnswvector.Open(ctx,base,base,embedder,hnswvector.Options{M:16,LevelProbability:.25,EfSearch:128});if err!=nil{b.Fatal(err)}
			route,err:=vectorroute.New(embedder,ann,store);if err!=nil{b.Fatal(err)}
			request:=domain.MemorySearchRequest{Query:"Hippora cognitive memory retrieval benchmark",VisibleScopes:[]domain.Scope{scope},Limit:10}
			b.ReportAllocs();b.ReportMetric(float64(count),"vectors/op");b.ResetTimer()
			for i:=0;i<b.N;i++{if _,err:=route.Search(ctx,request);err!=nil{b.Fatal(err)}}
		})
	}
}
