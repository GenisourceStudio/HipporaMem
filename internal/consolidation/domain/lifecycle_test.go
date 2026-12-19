package domain

import (
	"testing"
	"time"

	core "hippora/internal/core/domain"
)

func TestPlanLifecycleTransitionRules(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	plan := Plan{
		ID: "plan-1",
		Scope: core.Scope{Type: core.ScopePersonal},
		Candidate: core.MemoryCandidate{Type: "fact", Content: "A stable fact", Confidence: .9, Importance: .8},
		Decision: Decision{Action: ActionNoop, Confidence: .9},
		CreatedAt: now,
	}
	prepared, err := NewPreparedPlanRecord(plan, now)
	if err != nil { t.Fatal(err) }
	if !prepared.CanTransitionTo(PlanApplied) || !prepared.CanTransitionTo(PlanRejected) || !prepared.CanTransitionTo(PlanStale) {
		t.Fatal("prepared plan should allow applied, rejected, and stale transitions")
	}
	if prepared.CanTransitionTo(PlanPrepared) { t.Fatal("prepared plan must not transition to itself") }
	appliedAt := now.Add(time.Second)
	applied := prepared
	applied.Status = PlanApplied
	applied.AppliedAt = &appliedAt
	applied.UpdatedAt = appliedAt
	if err := applied.Validate(); err != nil { t.Fatal(err) }
	if applied.CanTransitionTo(PlanRejected) { t.Fatal("applied plan must be terminal") }
}
