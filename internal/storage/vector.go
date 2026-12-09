// Package storage (vector.go) defines the Vector Port: the narrow interfaces
// the Cognitive Core depends on for vector retrieval, independent of any
// concrete embedding provider or index implementation (docs 06 §4.11,
// docs 07 §6.3, docs 10 §8).
package storage

import (
	"context"

	"hippora/internal/domain"
)

// Vector is a fixed-dimension dense vector, or the abstraction over a sparse
// lexical vector. The concrete representation is owned by the Embedder; the
// Core only compares similarities through the VectorIndex.
type Vector interface {
	// Similarity returns the cosine similarity in [-1, 1] between this vector
	// and another produced by the same Embedder.
	Similarity(other Vector) float64
}

// DimensionalVector is an optional capability for vectors whose coordinate
// space has a measurable dimension. Persistent indexes use it to detect
// vectors that cannot be compared safely after a model or configuration change.
type DimensionalVector interface {
	Vector
	Dimension() int
}

// Embedder converts text into a Vector. Vectors from different Embedder
// instances (or model versions) must not be mixed (docs 07 §6.3).
type Embedder interface {
	// Embed produces a Vector for a piece of text.
	Embed(ctx context.Context, text string) (Vector, error)
	// ID identifies the embedding model/version so callers can detect
	// incompatible vectors.
	ID() string
}

// VectorIndex stores memory vectors and answers nearest-neighbor queries.
type VectorIndex interface {
	// Put indexes a memory's vector, keyed by memory ID.
	Put(ctx context.Context, memoryID domain.ID, vec Vector) error
	// Delete removes a memory's vector from the index.
	Delete(ctx context.Context, memoryID domain.ID) error
	// Search returns memory IDs ranked by similarity, highest first. A positive
	// limit caps the result count; a non-positive limit returns all qualifying
	// hits. Only results with similarity >= minSimilarity are returned (to avoid
	// flooding the candidate set with near-zero matches).
	Search(ctx context.Context, query Vector, limit int, minSimilarity float64) ([]VectorHit, error)
	// Close releases any resources.
	Close() error
}


// VectorCodec serializes vectors produced by a specific Embedder so a
// persistent VectorIndex can share them across local processes.
type VectorCodec interface {
	MarshalVector(Vector) ([]byte, error)
	UnmarshalVector([]byte) (Vector, error)
}

// VersionedVectorIndex is an optional capability for persistent indexes that
// can reject vectors generated from an outdated canonical memory version.
// The bool result is false when the memory no longer has the supplied version
// or has been deleted; this is not an operational error.
type VersionedVectorIndex interface {
	PutIfCurrent(ctx context.Context, memoryID domain.ID, version int, vec Vector) (bool, error)
}

// VectorIndexCleaner is an optional maintenance capability for removing
// derived vectors whose canonical memories are missing, deleted, or rejected.
// Implementations may clean across all model namespaces, not only the active one.
type VectorIndexCleaner interface {
	PruneUnsearchable(ctx context.Context) (int64, error)
}

// VectorIndexVersionLookup is an optional capability for indexes that can
// report whether a memory's vector was generated from its current canonical
// version. Rebuild uses it to avoid re-embedding unchanged memories at every
// process startup.
type VectorIndexVersionLookup interface {
	HasVersion(ctx context.Context, memoryID domain.ID, version int) (bool, error)
}

// VectorIndexLookup is an optional capability implemented by indexes that can
// report whether a memory already has a persisted vector.
type VectorIndexLookup interface {
	Has(ctx context.Context, memoryID domain.ID) (bool, error)
}

// VectorHit is a single nearest-neighbor result with its similarity score.
type VectorHit struct {
	MemoryID   domain.ID
	Similarity float64
}
