package ports

import (
	"context"

	consolidation "hippora/internal/consolidation/domain"
)

// PlanRepository persists immutable plans and their lifecycle metadata.
// Transition must be an atomic compare-and-swap on the expected status.
type PlanRepository interface {
	SavePrepared(context.Context, consolidation.PlanRecord) error
	Get(context.Context, string) (consolidation.PlanRecord, error)
	Transition(context.Context, string, consolidation.PlanStatus, consolidation.PlanStatus, string, time.Time) (consolidation.PlanRecord, error)
}
