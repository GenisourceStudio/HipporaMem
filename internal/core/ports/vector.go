// Package ports contains optional capabilities consumed by Core Application.
package ports

import (
	"context"
	"time"

	"hippora/internal/core/domain"
)

// Vector is an embedding value produced by a single compatible model space.
type Vector interface {
	Similarity(Vector) float64
}

type DimensionalVector interface {
	Vector
	Dimension() int
}

// Float32Vector exposes dense float32 coordinates for optional ANN indexes.
type Float32Vector interface {
	Vector
	Float32Values() []float32
}

// VectorEmbedder produces and serializes vectors in one model namespace.
// ID must be stable across processes and must change when model weights or
// tokenization/configuration change.
type VectorEmbedder interface {
	ID() string
	Embed(context.Context,string) (Vector,error)
	MarshalVector(Vector) ([]byte,error)
	UnmarshalVector([]byte) (Vector,error)
}

type StoredVector struct {
	MemoryID domain.MemoryID
	Payload []byte
	MemoryUpdatedAt string
}

type StoredVectorSnapshot struct {
	MemoryID domain.MemoryID
	Payload []byte
	MemoryUpdatedAt string
	Scope domain.Scope
	Status domain.MemoryStatus
}

type VectorIndexSnapshot interface {
	ListCurrentVectorsByModel(context.Context, string) ([]StoredVectorSnapshot, error)
}

type VectorSearchHit struct {
	MemoryID domain.MemoryID
	Similarity float64
	MemoryUpdatedAt string
}

// ApproximateVectorIndex applies Scope and lifecycle filters during ANN recall.
type ApproximateVectorIndex interface {
	SearchNearest(context.Context, string, Vector, []domain.Scope, bool, int) ([]VectorSearchHit, error)
}

// VectorIndex is a rebuildable storage adapter. Implementations must only
// return vectors whose canonical Memory still exists, is visible in one of
// the requested scopes, and has the same UpdatedAt value as the indexed
// snapshot. This prevents stale derived vectors from leaking into retrieval.
type VectorIndex interface {
	HasCurrent(context.Context, domain.MemoryID, string, time.Time) (bool, error)
	PutIfCurrent(context.Context,domain.Memory,string,[]byte) (bool,error)
	DeleteMemory(context.Context,domain.MemoryID) error
	ListVectors(context.Context,string,[]domain.Scope,bool) ([]StoredVector,error)
}

// MemoryVectorIndexer maintains a derived index after Core transactions.
// A false "current" result from VectorIndex means a newer Memory revision won
// the race and is not an operational error.
type MemoryVectorIndexer interface {
	IndexMemory(context.Context,domain.Memory) error
	DeleteMemory(context.Context,domain.MemoryID) error
}
