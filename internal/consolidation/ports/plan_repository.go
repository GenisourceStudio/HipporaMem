package ports

import (
	"context"
	"errors"
	"time"

	consolidation "hippora/internal/consolidation/domain"
)

var (
	ErrPlanNotFound = errors.New("consolidation plan not found")
	ErrPlanStateConflict = errors.New("consolidation plan lifecycle state conflict")
)

// PlanRepository persists immutable plans and their lifecycle metadata.
// Transition must be an atomic compare-and-swap on the expected status.
type PlanRepository interface {
	SavePrepared(context.Context, consolidation.PlanRecord) error
	Get(context.Context, string) (consolidation.PlanRecord, error)
	Approve(context.Context, string, string, time.Time) (consolidation.PlanRecord, error)
	Transition(context.Context, string, consolidation.PlanStatus, consolidation.PlanStatus, string, time.Time) (consolidation.PlanRecord, error)
}
