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
