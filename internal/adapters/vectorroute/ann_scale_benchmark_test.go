package vectorroute_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/hnswvector"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// scaleBenchmarkSizes returns the RET-009 scale sizes. They default to
// 10k/50k/100k; HIPPORA_ANN_SCALE overrides with comma-separated numbers so
// a quick smoke run does not need the full hour-long benchmark.
func scaleBenchmarkSizes() []int {
	raw := strings.TrimSpace(os.Getenv("HIPPORA_ANN_SCALE"))
	if raw == "" {
		return []int{10000, 50000, 100000}
	}
	var sizes []int
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err == nil && n > 0 {
			sizes = append(sizes, n)
		}
	}
	if len(sizes) == 0 {
		return []int{10000, 50000, 100000}
	}
	return sizes
}

// seedScaleFixture builds the deterministic synthetic fixture (128
// dimensions, same embedder as ann_baseline_benchmark_test.go) and returns
// the opened store, vector index and the seeded memories. The caller owns
// closing the resources.
func seedScaleFixture(b *testing.B, databasePath string, count int) (*sqlitecore.Store, *sqlitevector.Index, []domain.Memory, annBenchmarkEmbedder) {
	b.Helper()
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, databasePath)
	if err != nil {
		b.Fatalf("open Core SQLite: %v", err)
	}
	index, err := sqlitevector.Open(ctx, databasePath)
	if err != nil {
		_ = store.Close()
		b.Fatalf("open SQLite Vector Index: %v", err)
	}
	embedder := annBenchmarkEmbedder{}
	scope := domain.Scope{Type: domain.ScopeProject, ID: "ann-scale-project"}
	createdAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	memories := make([]domain.Memory, count)
	start := time.Now()
	err = store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		for i := 0; i < count; i++ {
			m := domain.Memory{
				ID: domain.MemoryID(fmt.Sprintf("ann-scale-%08d", i)), Type: "fact",
				Content: fmt.Sprintf("Hippora memory retrieval benchmark record number %d about cognitive systems", i),
				Scope:   scope, Importance: .7, Confidence: .95, Status: domain.MemoryActive,
				CreatedAt: createdAt, UpdatedAt: createdAt,
			}
			if err := tx.Memories().CreateMemory(ctx, m); err != nil {
				return err
			}
			memories[i] = m
		}
		return nil
	})
	if err != nil {
		_ = index.Close()
		_ = store.Close()
		b.Fatalf("seed canonical Core Memories: %v", err)
	}
	for _, m := range memories {
		v, err := embedder.Embed(ctx, m.Content)
		if err != nil {
			b.Fatal(err)
		}
		payload, err := embedder.MarshalVector(v)
		if err != nil {
			b.Fatal(err)
		}
		ok, err := index.PutIfCurrent(ctx, m, embedder.ID(), payload)
		if err != nil || !ok {
			b.Fatalf("index memory %s: ok=%v err=%v", m.ID, ok, err)
		}
	}
	b.Logf("scale fixture: memories=%d seed_and_embed_wall=%s", count, time.Since(start).Round(time.Millisecond))
	return store, index, memories, embedder
}

// BenchmarkRetExpr009Exact measures the exact SQLite Vector Route at
// RET-009 scales. Enable with HIPPORA_ANN_SCALE=10000,50000,100000 (also
// works under go test -bench; it is a Benchmark so `go test` skips it).
func BenchmarkRetExpr009Exact(b *testing.B) {
	for _, count := range scaleBenchmarkSizes() {
		b.Run(fmt.Sprintf("memories=%d", count), func(b *testing.B) {
			ctx := context.Background()
			db := filepath.Join(b.TempDir(), "ret009-exact.db")
			store, index, _, embedder := seedScaleFixture(b, db, count)
			b.Cleanup(func() { _ = index.Close(); _ = store.Close() })
			route, err := vectorroute.New(embedder, index, store)
			if err != nil {
				b.Fatal(err)
			}
			request := domain.MemorySearchRequest{Query: "Hippora cognitive memory retrieval benchmark", VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "ann-scale-project"}}, Limit: 10}
			b.ReportAllocs()
			b.ReportMetric(float64(count), "vectors/op")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := route.Search(ctx, request); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkRetExpr009HNSW measures the filter-aware HNSW route (M=16,
// EfSearch=128) at RET-009 scales. This is a synthetic 128-dim fixture:
// latency/build numbers only, NOT semantic recall quality.
func BenchmarkRetExpr009HNSW(b *testing.B) {
	for _, count := range scaleBenchmarkSizes() {
		b.Run(fmt.Sprintf("memories=%d", count), func(b *testing.B) {
			ctx := context.Background()
			db := filepath.Join(b.TempDir(), "ret009-hnsw.db")
			store, index, _, embedder := seedScaleFixture(b, db, count)
			b.Cleanup(func() { _ = index.Close(); _ = store.Close() })
			startBuild := time.Now()
			ann, err := hnswvector.Open(ctx, index, index, embedder, hnswvector.Options{M: 16, LevelProbability: .25, EfSearch: 128})
			if err != nil {
				b.Fatal(err)
			}
			b.Logf("hnsw build: memories=%d wall=%s", count, time.Since(startBuild).Round(time.Millisecond))
			route, err := vectorroute.New(embedder, ann, store)
			if err != nil {
				b.Fatal(err)
			}
			request := domain.MemorySearchRequest{Query: "Hippora cognitive memory retrieval benchmark", VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "ann-scale-project"}}, Limit: 10}
			b.ReportAllocs()
			b.ReportMetric(float64(count), "vectors/op")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := route.Search(ctx, request); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
