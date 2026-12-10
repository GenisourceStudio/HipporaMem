package ports

import (
	"context"

	"hippora/internal/core/domain"
)

// ConsolidationExecutor is the sole Core boundary for applying a
// consolidation request. Implementations must revalidate snapshots and commit
// all canonical changes plus the operation ledger in one Unit of Work.
type ConsolidationExecutor interface {
	ExecuteConsolidation(context.Context, domain.ConsolidationRequest) (domain.ConsolidationResult, error)
}
