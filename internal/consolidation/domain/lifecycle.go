package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// PlanStatus is the durable lifecycle state of a prepared consolidation plan.
type PlanStatus string

const (
	PlanPrepared PlanStatus = "prepared"
	PlanApplied  PlanStatus = "applied"
	PlanRejected PlanStatus = "rejected"
	PlanStale    PlanStatus = "stale"
)

// PlanRecord stores an immutable Plan together with its mutable lifecycle
// metadata. The Plan itself must never be rewritten after preparation.
type PlanRecord struct {
	Plan             Plan      `json:"plan"`
	Status           PlanStatus `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	AppliedAt        *time.Time `json:"applied_at,omitempty"`
	ApprovedAt       *time.Time `json:"approved_at,omitempty"`
	ApprovedBy       string    `json:"approved_by,omitempty"`
	RejectionReason  string    `json:"rejection_reason,omitempty"`
}

func NewPreparedPlanRecord(plan Plan, now time.Time) (PlanRecord, error) {
	if err := plan.Validate(); err != nil { return PlanRecord{}, fmt.Errorf("validate plan: %w", err) }
	if now.IsZero() { return PlanRecord{}, errors.New("plan record timestamp is required") }
	now = now.UTC()
	return PlanRecord{Plan:plan, Status:PlanPrepared, CreatedAt:now, UpdatedAt:now}, nil
}

func (r PlanRecord) Validate() error {
	if err := r.Plan.Validate(); err != nil { return fmt.Errorf("invalid lifecycle plan: %w", err) }
	if r.Status != PlanPrepared && r.Status != PlanApplied && r.Status != PlanRejected && r.Status != PlanStale {
		return fmt.Errorf("unsupported consolidation plan status %q", r.Status)
	}
	if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() { return errors.New("plan lifecycle timestamps are required") }
	if r.UpdatedAt.Before(r.CreatedAt) { return errors.New("plan updated_at cannot precede created_at") }
	if !r.CreatedAt.Equal(r.Plan.CreatedAt) { return errors.New("plan record created_at must match immutable plan created_at") }
	if r.ApprovedAt != nil {
		if r.ApprovedAt.IsZero() || r.ApprovedAt.Before(r.CreatedAt) || r.ApprovedAt.After(r.UpdatedAt) {
			return errors.New("plan approval timestamp is outside the lifecycle interval")
		}
	}
	switch r.Status {
	case PlanApplied:
		if r.AppliedAt == nil || r.AppliedAt.IsZero() { return errors.New("applied plan requires applied_at") }
		if r.AppliedAt.Before(r.CreatedAt) { return errors.New("plan applied_at cannot precede created_at") }
		if (r.ApprovedAt == nil) != (strings.TrimSpace(r.ApprovedBy) == "") { return errors.New("plan approval timestamp and approver must be set together") }
	case PlanRejected:
		if r.ApprovedAt != nil || r.ApprovedBy != "" { return errors.New("rejected plan must not retain approval metadata") }
		if strings.TrimSpace(r.RejectionReason) == "" { return errors.New("rejected plan requires a reason") }
	case PlanPrepared, PlanStale:
		if r.AppliedAt != nil { return errors.New("non-applied plan must not have applied_at") }
		if (r.ApprovedAt == nil) != (strings.TrimSpace(r.ApprovedBy) == "") { return errors.New("plan approval timestamp and approver must be set together") }
	}
	return nil
}

// CanTransitionTo defines the only permitted state transitions.
func (r PlanRecord) CanTransitionTo(next PlanStatus) bool {
	switch r.Status {
	case PlanPrepared:
		return next == PlanApplied || next == PlanRejected || next == PlanStale
	default:
		return false
	}
}
