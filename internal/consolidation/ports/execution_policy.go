package ports

import (
	"context"
	"errors"

	consolidation "hippora/internal/consolidation/domain"
)

var ErrApprovalRequired = errors.New("consolidation plan requires explicit human approval")

// ExecutionPolicy is independent from LLM confidence and decides whether a
// persisted plan may cross the Core mutation boundary.
type ExecutionPolicy interface {
	AuthorizeExecution(context.Context, consolidation.PlanRecord) error
}

type AllowPreparedExecution struct{}

func (AllowPreparedExecution) AuthorizeExecution(_ context.Context, record consolidation.PlanRecord) error {
	if record.Status != consolidation.PlanPrepared && record.Status != consolidation.PlanApplied {
		return errors.New("plan is not executable in its current lifecycle state")
	}
	return nil
}

type RequireHumanApproval struct{}

func (RequireHumanApproval) AuthorizeExecution(_ context.Context, record consolidation.PlanRecord) error {
	if record.Status != consolidation.PlanPrepared && record.Status != consolidation.PlanApplied {
		return errors.New("plan is not executable in its current lifecycle state")
	}
	if record.ApprovedAt == nil || record.ApprovedBy == "" {
		return ErrApprovalRequired
	}
	return nil
}
