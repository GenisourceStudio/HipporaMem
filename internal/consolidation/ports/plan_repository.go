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

// PlanRepository persists immutable plans, lifecycle metadata, and audit facts.
// Transition must be an atomic compare-and-swap on the expected status.
type PlanRepository interface {
	SavePrepared(context.Context, consolidation.PlanRecord) error
	Get(context.Context, string) (consolidation.PlanRecord, error)
	List(context.Context, consolidation.PlanListFilter) ([]consolidation.PlanRecord, error)
	Events(context.Context, string, int) ([]consolidation.PlanEvent, error)
	AppendEvent(context.Context, consolidation.PlanEvent) error
	Approve(context.Context, string, string, time.Time) (consolidation.PlanRecord, error)
	Transition(context.Context, string, consolidation.PlanStatus, consolidation.PlanStatus, string, time.Time) (consolidation.PlanRecord, error)
}
