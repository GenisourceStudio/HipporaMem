package optimization

import (
	"context"
	"testing"
	"time"

	"hippora/internal/consolidation/proposal"
	core "hippora/internal/core/domain"
)

func rel(id, from, to string, kind core.RelationType, weight float64) core.MemoryRelation {
	return core.MemoryRelation{
		ID:        core.RelationID(id),
		From:      core.MemoryID(from),
		To:        core.MemoryID(to),
		Type:      kind,
		Weight:    weight,
		CreatedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
	}
}

func TestAnalyzeDetectsExactDuplicate(t *testing.T) {
	r1 := rel("r1", "a", "b", core.RelationSupports, 0.9)
	r2 := rel("r2", "a", "b", core.RelationSupports, 0.85)
	analysis := Analyze([]core.MemoryRelation{r2, r1})
	if len(analysis.Findings) != 1 {
		t.Fatalf("findings = %+v", analysis.Findings)
	}
	finding := analysis.Findings[0]
	if finding.Kind != KindExactDuplicate || finding.Keep == nil || finding.Keep.ID != "r1" {
		t.Fatalf("unexpected finding: %+v", finding)
	}
	if len(finding.Remove) != 1 || finding.Remove[0].ID != "r2" {
		t.Fatalf("unexpected removals: %+v", finding.Remove)
	}
	if finding.Risk != proposal.RiskLow {
		t.Fatalf("risk = %s, want low", finding.Risk)
	}
	if len(analysis.Skipped) != 0 {
		t.Fatalf("unexpected skipped: %+v", analysis.Skipped)
	}
}

func TestAnalyzeDetectsSymmetricDuplicate(t *testing.T) {
	forward := rel("f", "a", "b", core.RelationRelatedTo, 0.5)
	reverse := rel("v", "b", "a", core.RelationRelatedTo, 0.5)
	analysis := Analyze([]core.MemoryRelation{forward, reverse})
	if len(analysis.Findings) != 1 || analysis.Findings[0].Kind != KindSymmetricDuplicate {
		t.Fatalf("findings = %+v", analysis.Findings)
	}
}

func TestAnalyzeDetectsWeakRedundantRelation(t *testing.T) {
	strong := rel("strong", "a", "b", core.RelationSupports, 0.9)
	weak := rel("weak", "a", "b", core.RelationRelatedTo, 0.4)
	analysis := Analyze([]core.MemoryRelation{strong, weak})
	if len(analysis.Findings) != 1 {
		t.Fatalf("findings = %+v", analysis.Findings)
	}
	finding := analysis.Findings[0]
	if finding.Kind != KindWeakRedundant || len(finding.Remove) != 1 || finding.Remove[0].ID != "weak" {
		t.Fatalf("unexpected finding: %+v", finding)
	}
	if finding.Risk != proposal.RiskMedium {
		t.Fatalf("risk = %s, want medium", finding.Risk)
	}
}

func TestAnalyzeSkipsInvalidRelations(t *testing.T) {
	self := rel("self", "a", "a", core.RelationSupports, 0.5)
	overweight := rel("over", "a", "b", core.RelationSupports, 1.5)
	analysis := Analyze([]core.MemoryRelation{self, overweight})
	if len(analysis.Findings) != 0 || len(analysis.Skipped) != 2 {
		t.Fatalf("analysis = %+v", analysis)
	}
}

func TestPlanIsDeterministicAndEvaluable(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	planner := NewPlanner(func() time.Time { return now })
	relations := []core.MemoryRelation{
		rel("r1", "a", "b", core.RelationSupports, 0.9),
		rel("r2", "a", "b", core.RelationSupports, 0.85),
		rel("r3", "a", "b", core.RelationRelatedTo, 0.4),
	}
	shuffled := []core.MemoryRelation{relations[2], relations[0], relations[1]}
	first, err := planner.Plan(relations)
	if err != nil {
		t.Fatal(err)
	}
	second, err := planner.Plan(shuffled)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Proposal.Fingerprint != second.Proposal.Fingerprint {
		t.Fatal("optimization batch is not order-invariant")
	}
	if first.Before.Total != 3 || first.After.Total != 1 || first.Improvement.RelationsRemoved != 2 {
		t.Fatalf("unexpected metrics: %+v", first)
	}
	if first.After.ExactDuplicates != 0 || first.After.WeakRedundant != 0 {
		t.Fatalf("redundancy was not removed: %+v", first.After)
	}
}

func TestPlanAndReviewStoreAreNonDestructive(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 13, 0, 0, 0, time.UTC)
	planner := NewPlanner(func() time.Time { return now })
	original := []core.MemoryRelation{
		rel("r1", "a", "b", core.RelationSupports, 0.9),
		rel("r2", "a", "b", core.RelationSupports, 0.85),
	}
	batch, err := planner.Plan(original)
	if err != nil {
		t.Fatal(err)
	}
	store := NewReviewStore()
	if err := store.Submit(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := store.Submit(ctx, batch); err != nil {
		t.Fatalf("re-submitting an identical proposal should be idempotent: %v", err)
	}
	entry, ok, err := store.Get(ctx, batch.ID)
	if err != nil || !ok {
		t.Fatalf("Get = (%+v,%v,%v)", entry, ok, err)
	}
	if entry.Fingerprint != batch.Proposal.Fingerprint || entry.Risk != batch.Proposal.Risk {
		t.Fatalf("review entry mismatch: %+v", entry)
	}
	if err := store.Approve(ctx, batch.ID, "reviewer-1", now); err != nil {
		t.Fatal(err)
	}
	if err := store.Reject(ctx, batch.ID, "too late", now); err == nil {
		t.Fatal("Reject accepted an already-approved proposal")
	}
	if len(original) != 2 || original[0].ID != "r1" || original[1].ID != "r2" {
		t.Fatal("planning or approval mutated the caller's relation graph")
	}
}

func TestReviewStoreRejectsFingerprintMismatch(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	planner := NewPlanner(func() time.Time { return now })
	relations := []core.MemoryRelation{
		rel("r1", "a", "b", core.RelationSupports, 0.9),
		rel("r2", "a", "b", core.RelationSupports, 0.85),
	}
	batch, err := planner.Plan(relations)
	if err != nil {
		t.Fatal(err)
	}
	store := NewReviewStore()
	if err := store.Submit(ctx, batch); err != nil {
		t.Fatal(err)
	}
	tampered := batch
	tampered.Proposal = batch.Proposal
	tampered.Proposal.Relations = append([]core.MemoryRelation(nil), batch.Proposal.Relations...)
	tampered.Proposal.Relations[0].Weight = 0.7
	fingerprint, err := tampered.Proposal.ComputeFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	tampered.Proposal.Fingerprint = fingerprint
	tampered.After = Evaluate(Simulate(relations, tampered.Proposal))
	tampered.Improvement = Compare(tampered.Before, tampered.After)
	if err := tampered.Validate(); err != nil {
		t.Fatalf("tampered batch should still be structurally valid: %v", err)
	}
	if err := store.Submit(ctx, tampered); err == nil {
		t.Fatal("ReviewStore accepted a proposal with a different fingerprint")
	}
}

func TestRollbackProposalRestoresOriginalGraph(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 14, 0, 0, 0, time.UTC)
	planner := NewPlanner(func() time.Time { return now })
	original := []core.MemoryRelation{
		rel("r1", "a", "b", core.RelationSupports, 0.9),
		rel("r2", "a", "b", core.RelationSupports, 0.85),
	}
	batch, err := planner.Plan(original)
	if err != nil {
		t.Fatal(err)
	}
	rollback, err := RollbackProposal(batch, now)
	if err != nil {
		t.Fatal(err)
	}
	if rollback.Action != ActionRestore || rollback.BatchID != batch.ID {
		t.Fatalf("unexpected rollback proposal: %+v", rollback)
	}
	after := Simulate(original, batch.Proposal)
	restored := Simulate(after, rollback)
	if len(restored) != len(original) {
		t.Fatalf("rollback restored %d relations, want %d", len(restored), len(original))
	}
	if Evaluate(restored).Total != Evaluate(original).Total {
		t.Fatal("rollback did not restore graph size")
	}
	store := NewReviewStore()
	if err := store.SubmitRollback(ctx, batch, rollback); err != nil {
		t.Fatal(err)
	}
	if err := store.ApproveRollback(ctx, batch.ID, "reviewer-2", now); err != nil {
		t.Fatal(err)
	}
}

func TestPlanRejectsGraphWithoutFindings(t *testing.T) {
	planner := NewPlanner(func() time.Time { return time.Now().UTC() })
	if _, err := planner.Plan([]core.MemoryRelation{rel("solo", "a", "b", core.RelationSupports, 0.9)}); err == nil {
		t.Fatal("Plan accepted a graph with no optimization opportunities")
	}
}
