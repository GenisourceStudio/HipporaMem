package proposal

import (
	"context"
	"testing"
	"time"

	consolidation "hippora/internal/consolidation/domain"
	"hippora/internal/consolidation/ports"
	core "hippora/internal/core/domain"
)

func TestClassifyRisk(t *testing.T) {
	if Classify(consolidation.Decision{Action: consolidation.ActionCreate}) != RiskLow {
		t.Fatal("create should be low")
	}
	if Classify(consolidation.Decision{Action: consolidation.ActionMerge}) != RiskHigh {
		t.Fatal("merge should be high")
	}
	if Classify(consolidation.Decision{Action: consolidation.ActionUpdate}) != RiskMedium {
		t.Fatal("update should be medium")
	}
	if Classify(consolidation.Decision{Action: consolidation.ActionNoop, Relations: []consolidation.RelationProposal{{}}}) != RiskMedium {
		t.Fatal("relation should be medium")
	}
	if Classify(consolidation.Decision{Action: "unknown"}) != RiskHigh {
		t.Fatal("unknown action should fail closed")
	}
}

func validDecision(action consolidation.Action) consolidation.Decision {
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	target := consolidation.TargetSnapshot{MemoryID: "m1", Scope: scope, UpdatedAt: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}
	candidate := core.MemoryCandidate{Type: "fact", Content: "uses SQLite", Confidence: 0.9, Importance: 0.7}
	switch action {
	case consolidation.ActionUpdate:
		return consolidation.Decision{Action: action, Targets: []consolidation.TargetSnapshot{target}, Proposed: &candidate, Confidence: 0.9}
	case consolidation.ActionMerge:
		target2 := target
		target2.MemoryID = "m2"
		return consolidation.Decision{Action: action, SurvivorID: "m1", Targets: []consolidation.TargetSnapshot{target, target2}, Proposed: &candidate, Confidence: 0.9}
	case consolidation.ActionRelate:
		return consolidation.Decision{Action: action, Targets: []consolidation.TargetSnapshot{target}, Relations: []consolidation.RelationProposal{{TargetID: "m1", Type: core.RelationRefines, Weight: 0.8}}, Confidence: 0.9}
	default:
		return consolidation.Decision{Action: action, Confidence: 0.9}
	}
}

func proposalRecord(t *testing.T, action consolidation.Action) (consolidation.PlanRecord, string) {
	t.Helper()
	now := time.Now().UTC()
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	candidate := core.MemoryCandidate{Type: "fact", Content: "uses SQLite WAL", Confidence: 0.9, Importance: 0.7}
	plan := consolidation.Plan{ID: "plan-1", Scope: scope, Candidate: candidate,
		Decision: validDecision(action), CreatedAt: now}
	fp, err := plan.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	record, err := consolidation.NewPreparedPlanRecord(plan, now)
	if err != nil {
		t.Fatal(err)
	}
	return record, fp
}

func TestGateBlocksUnapprovedHighRiskAndAllowsAfterApproval(t *testing.T) {
	ctx := context.Background()
	record, fp := proposalRecord(t, consolidation.ActionMerge)
	store := NewStore()
	gate, err := NewGate(store, ports.AllowPreparedExecution{})
	if err != nil {
		t.Fatal(err)
	}
	if err := gate.AuthorizeExecution(ctx, record); err == nil {
		t.Fatal("high risk without proposal must be blocked")
	}
	p := Proposal{ID: "p1", PlanID: "plan-1", Fingerprint: fp, Risk: RiskHigh, Rationale: "merge duplicates", CreatedAt: time.Now().UTC()}
	if err := store.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := gate.AuthorizeExecution(ctx, record); err == nil {
		t.Fatal("unapproved proposal must be blocked")
	}
	// mismatched fingerprint must stay blocked
	bad := Proposal{ID: "p2", PlanID: "plan-1", Fingerprint: "other", Risk: RiskHigh, Rationale: "x", CreatedAt: time.Now().UTC()}
	store2 := NewStore()
	_ = store2.Create(ctx, bad)
	gate2, _ := NewGate(store2, ports.AllowPreparedExecution{})
	if err := gate2.AuthorizeExecution(ctx, record); err == nil {
		t.Fatal("mismatched fingerprint must be blocked")
	}
	if err := store.Approve(ctx, "plan-1", "reviewer", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := gate.AuthorizeExecution(ctx, record); err != nil {
		t.Fatalf("after approval: %v", err)
	}
}

func TestGateLowRiskAndReplayBypassProposal(t *testing.T) {
	ctx := context.Background()
	low, _ := proposalRecord(t, consolidation.ActionCreate)
	gate, _ := NewGate(NewStore(), ports.AllowPreparedExecution{})
	if err := gate.AuthorizeExecution(ctx, low); err != nil {
		t.Fatalf("low risk should pass base policy: %v", err)
	}
	high, _ := proposalRecord(t, consolidation.ActionMerge)
	high.Status = consolidation.PlanApplied
	if err := gate.AuthorizeExecution(ctx, high); err != nil {
		t.Fatalf("applied replay should pass: %v", err)
	}
}

func TestProposalLifecycle(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	p := Proposal{ID: "p1", PlanID: "plan", Fingerprint: "fp", Risk: RiskMedium, Rationale: "review", CreatedAt: time.Now().UTC()}
	if err := s.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, p); err != nil {
		t.Fatal("idempotent create should pass")
	}
	if err := s.Approve(ctx, "plan", "r", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := s.Reject(ctx, "plan", "x", time.Now().UTC()); err == nil {
		t.Fatal("resolved proposal cannot be rejected")
	}
}
