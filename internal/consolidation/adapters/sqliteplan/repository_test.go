package sqliteplan

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	core "hippora/internal/core/domain"
	consolidation "hippora/internal/consolidation/domain"
	"hippora/internal/consolidation/ports"
)

func testRecord(t *testing.T) consolidation.PlanRecord {
	t.Helper()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	candidate := core.MemoryCandidate{Type: "project_fact", Content: "Hippora uses SQLite WAL", Confidence: .95, Importance: .8}
	plan := consolidation.Plan{
		ID: "plan-test-1", Scope: scope, Candidate: candidate,
		Decision: consolidation.Decision{Action: consolidation.ActionNoop, Confidence: .91, Rationale: "No new fact."},
		CreatedAt: now,
	}
	record, err := consolidation.NewPreparedPlanRecord(plan, now)
	if err != nil { t.Fatal(err) }
	return record
}

func TestRepositoryPersistsImmutablePlanAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "plans.db")
	repo, err := Open(ctx, path)
	if err != nil { t.Fatal(err) }
	record := testRecord(t)
	if err := repo.SavePrepared(ctx, record); err != nil { t.Fatal(err) }
	if err := repo.Close(); err != nil { t.Fatal(err) }

	reopened, err := Open(ctx, path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	got, err := reopened.Get(ctx, record.Plan.ID)
	if err != nil { t.Fatal(err) }
	if got.Status != consolidation.PlanPrepared || got.Plan.ID != record.Plan.ID {
		t.Fatalf("unexpected persisted record: %+v", got)
	}
	fp1, _ := got.Plan.Fingerprint()
	fp2, _ := record.Plan.Fingerprint()
	if fp1 != fp2 { t.Fatal("persisted plan fingerprint changed after restart") }
}

func TestRepositoryTransitionsAreCompareAndSwapAndTerminal(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, filepath.Join(t.TempDir(), "plans.db"))
	if err != nil { t.Fatal(err) }
	defer repo.Close()
	record := testRecord(t)
	if err := repo.SavePrepared(ctx, record); err != nil { t.Fatal(err) }

	appliedAt := record.CreatedAt.Add(time.Minute)
	applied, err := repo.Transition(ctx, record.Plan.ID, consolidation.PlanPrepared, consolidation.PlanApplied, "", appliedAt)
	if err != nil { t.Fatal(err) }
	if applied.Status != consolidation.PlanApplied || applied.AppliedAt == nil {
		t.Fatalf("unexpected applied record: %+v", applied)
	}
	if _, err := repo.Transition(ctx, record.Plan.ID, consolidation.PlanPrepared, consolidation.PlanRejected, "late reject", appliedAt.Add(time.Minute)); !errors.Is(err, ports.ErrPlanStateConflict) {
		t.Fatalf("error = %v, want state conflict", err)
	}
	if _, err := repo.Transition(ctx, record.Plan.ID, consolidation.PlanApplied, consolidation.PlanRejected, "late reject", appliedAt.Add(time.Minute)); err == nil {
		t.Fatal("expected terminal transition to be rejected")
	}
}

func TestRepositoryRejectRequiresReasonAndPreparedOnly(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, filepath.Join(t.TempDir(), "plans.db"))
	if err != nil { t.Fatal(err) }
	defer repo.Close()
	record := testRecord(t)
	if err := repo.SavePrepared(ctx, record); err != nil { t.Fatal(err) }
	if _, err := repo.Transition(ctx, record.Plan.ID, consolidation.PlanPrepared, consolidation.PlanRejected, "", record.CreatedAt.Add(time.Second)); err == nil {
		t.Fatal("expected rejection reason validation")
	}
	rejected, err := repo.Transition(ctx, record.Plan.ID, consolidation.PlanPrepared, consolidation.PlanRejected, "human review rejected", record.CreatedAt.Add(time.Second))
	if err != nil { t.Fatal(err) }
	if rejected.Status != consolidation.PlanRejected || rejected.RejectionReason != "human review rejected" {
		t.Fatalf("unexpected rejected record: %+v", rejected)
	}
}

func TestRepositoryRejectsDifferentPlanForSameID(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, filepath.Join(t.TempDir(), "plans.db"))
	if err != nil { t.Fatal(err) }
	defer repo.Close()
	record := testRecord(t)
	if err := repo.SavePrepared(ctx, record); err != nil { t.Fatal(err) }
	changed := record
	changed.Plan.Candidate.Content = "changed content"
	if err := repo.SavePrepared(ctx, changed); !errors.Is(err, ports.ErrPlanStateConflict) {
		t.Fatalf("error = %v, want plan state conflict", err)
	}
}

func TestRepositoryApprovalIsRecordedOnceWithoutExecuting(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, filepath.Join(t.TempDir(), "plans.db"))
	if err != nil { t.Fatal(err) }
	defer repo.Close()
	record := testRecord(t)
	if err := repo.SavePrepared(ctx, record); err != nil { t.Fatal(err) }

	approvedAt := record.CreatedAt.Add(time.Minute)
	approved, err := repo.Approve(ctx, record.Plan.ID, "reviewer@example.test", approvedAt)
	if err != nil { t.Fatal(err) }
	if approved.Status != consolidation.PlanPrepared || approved.ApprovedAt == nil || approved.ApprovedBy != "reviewer@example.test" {
		t.Fatalf("approval must not execute or change lifecycle state: %+v", approved)
	}
	if _, err := repo.Approve(ctx, record.Plan.ID, "second-reviewer", approvedAt.Add(time.Minute)); !errors.Is(err, ports.ErrPlanStateConflict) {
		t.Fatalf("second approval error = %v, want state conflict", err)
	}
	loaded, err := repo.Get(ctx, record.Plan.ID)
	if err != nil { t.Fatal(err) }
	if loaded.ApprovedBy != approved.ApprovedBy || loaded.Status != consolidation.PlanPrepared {
		t.Fatalf("approval was not persisted: %+v", loaded)
	}
}
