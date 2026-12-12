package ports

import (
	"context"
	"errors"

	"hippora/internal/core/domain"
)

var (
	ErrStaleConsolidationPlan = errors.New("stale consolidation plan")
	ErrConsolidationTargetUnavailable = errors.New("consolidation target unavailable")
)

// ConsolidationExecutor is the sole Core boundary for applying a
// consolidation request. Implementations must revalidate snapshots and commit
// all canonical changes plus the operation ledger in one Unit of Work.
type ConsolidationExecutor interface {
	ExecuteConsolidation(context.Context, domain.ConsolidationRequest) (domain.ConsolidationResult, error)
}

  
// MemoryMergeRelationRepository provides transactional graph rewiring for a
// Memory merge. Implementations must operate on the caller's Unit of Work.
type MemoryMergeRelationRepository interface {
	ListRelationsForMemories(context.Context, []domain.MemoryID) ([]domain.MemoryRelation, error)
	DeleteRelationsForMemories(context.Context, []domain.MemoryID) error
}
