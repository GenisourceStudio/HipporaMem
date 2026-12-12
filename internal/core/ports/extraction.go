package ports

import (
	"context"

	"hippora/internal/core/domain"
)

type MemoryExtractor interface {
	Extract(context.Context, domain.MemoryExtractionRequest) ([]domain.MemoryCandidate, error)
}
