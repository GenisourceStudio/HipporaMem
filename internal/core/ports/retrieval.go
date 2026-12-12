package ports

import (
	"context"

	"hippora/internal/core/domain"
)

// MemorySearchRoute is an independent candidate-recall channel. Route
// results must be ordered by descending relevance. Core applies Scope and
// lifecycle visibility checks again before RRF fusion.
type MemorySearchRoute interface {
	Name() string
	Search(context.Context,domain.MemorySearchRequest) ([]domain.Memory,error)
}

// MemoryReranker reorders an already-authorized candidate set. Implementations
// must return every supplied Memory ID exactly once and must not synthesize IDs.
type MemoryReranker interface {
	Rerank(context.Context, string, []domain.Memory) ([]domain.MemoryID, error)
}


// MemoryFacetSearch exposes structured metadata and recency retrieval without
// making the Core Application depend on a concrete database adapter.
type MemoryFacetSearch interface {
	SearchMemoriesByEntity(context.Context, domain.MemorySearchRequest) ([]domain.Memory, error)
	SearchMemoriesByTag(context.Context, domain.MemorySearchRequest) ([]domain.Memory, error)
	SearchRecentMemories(context.Context, domain.MemorySearchRequest) ([]domain.Memory, error)
}
