package domain

import "time"

type PlanEventType string

const (
	PlanEventPrepared PlanEventType = "prepared"
	PlanEventApproved PlanEventType = "approved"
	PlanEventApplied PlanEventType = "applied"
	PlanEventRejected PlanEventType = "rejected"
	PlanEventStale PlanEventType = "stale"
	PlanEventExecutionFailed PlanEventType = "execution_failed"
	PlanEventRecoveryAttempted PlanEventType = "recovery_attempted"
)

// PlanEvent is an append-only audit fact. Event payloads deliberately avoid
// copying candidate or memory content into the audit log.
type PlanEvent struct {
	ID int64 `json:"id"`
	PlanID string `json:"plan_id"`
	Type PlanEventType `json:"type"`
	Actor string `json:"actor,omitempty"`
	Reason string `json:"reason,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

type PlanListFilter struct {
	Status *PlanStatus
	Limit int
	BeforeID int64
}
