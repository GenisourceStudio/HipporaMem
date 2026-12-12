package ports

import (
	"context"
	consolidation "hippora/internal/consolidation/domain"
)

// PlanRecovery provides explicit recovery discovery without silently executing
// work during startup. The caller decides when to resume a persisted Plan.
type PlanRecovery interface {
	ListRecoverablePlans(context.Context, int) ([]consolidation.PlanRecord, error)
}
