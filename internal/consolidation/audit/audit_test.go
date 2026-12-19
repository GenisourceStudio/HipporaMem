package audit

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/consolidation/application"
	consolidation "hippora/internal/consolidation/domain"
	consolidationports "hippora/internal/consolidation/ports"
	core "hippora/internal/core/domain"
)

func newPreparedHarness(t *testing.T, policy consolidationports.ExecutionPolicy) (*Harness, consolidation.Plan) {
	t.Helper()
	h, err := NewHarness(filepath.Join(t.TempDir(), "plans.db"), policy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	plan, err := h.Service.Prepare(context.Background(), h.Fixture.Scope, h.Fixture.Candidate, "audit-key")
	if err != nil {
		t.Fatal(err)
	}
	return h, plan
}

func assertReport(t *testing.T, report Report) {
	t.Helper()
	for _, finding := range report.Findings {
		t.Log(finding.String())
	}
	if !report.Passed() {
		parts := make([]string, 0, len(report.Failures()))
		for _, failure := range report.Failures() {
			parts = append(parts, failure.String())
		}
		t.Fatalf("audit contract failed:\n%s", strings.Join(parts, "\n"))
	}
}

func TestAuditPlannerContractAgainstRealService(t *testing.T) {
	h, _ := newPreparedHarness(t, nil)
	report := AssertPlannerContract(context.Background(), h.Service, h.Fixture, "audit-key")
	assertReport(t, report)
}

func TestAuditExecutorContractAgainstRealService(t *testing.T) {
	h, plan := newPreparedHarness(t, nil)
	report := AssertExecutorContract(context.Background(), h.Service, h.Executor, plan, "audit-key")
	assertReport(t, report)
}

func TestAuditApprovalGateAgainstRealService(t *testing.T) {
	h, plan := newPreparedHarness(t, consolidationports.RequireHumanApproval{})
	report := AssertApprovalGate(context.Background(), h.Service, h.Executor, plan, "audit-key")
	assertReport(t, report)
}

func TestAuditStalePlanRecoveryAgainstRealService(t *testing.T) {
	h, plan := newPreparedHarness(t, nil)
	report := AssertStalePlanRecovery(context.Background(), h.Service, h.Executor, plan, "audit-key")
	assertReport(t, report)
}

// The following stubs prove the assertions actually detect contract
// violations instead of passing vacuously.

type driftingPlanner struct{ calls int }

func (p *driftingPlanner) Prepare(_ context.Context, scope core.Scope, candidate core.MemoryCandidate, _ string) (consolidation.Plan, error) {
	p.calls++
	return consolidation.Plan{
		ID:        fmt.Sprintf("drifting-plan-%d", p.calls),
		Scope:     scope,
		Candidate: candidate,
		Decision:  NewFixture().Decision,
		CreatedAt: NewFixture().Now.Add(time.Duration(p.calls) * time.Second),
	}, nil
}

func (p *driftingPlanner) GetPlan(context.Context, string) (consolidation.PlanRecord, error) {
	return consolidation.PlanRecord{}, errors.New("not persisted")
}

func TestAssertPlannerContractDetectsDriftingPlans(t *testing.T) {
	report := AssertPlannerContract(context.Background(), &driftingPlanner{}, NewFixture(), "key")
	if report.Passed() {
		t.Fatal("planner audit passed against a deliberately drifting planner")
	}
	found := false
	for _, failure := range report.Failures() {
		if failure.Check == "prepare-is-key-idempotent" || failure.Check == "fingerprint-is-stable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit missed the drift: %+v", report.Failures())
	}
}

type failingExecutorAPI struct{}

func (failingExecutorAPI) ExecutePlan(context.Context, consolidation.Plan, string) (application.Result, error) {
	return application.Result{}, errors.New("core unavailable")
}
func (failingExecutorAPI) GetPlan(context.Context, string) (consolidation.PlanRecord, error) {
	return consolidation.PlanRecord{}, errors.New("not found")
}
func (failingExecutorAPI) ApprovePlan(context.Context, string, string) (consolidation.PlanRecord, error) {
	return consolidation.PlanRecord{}, errors.New("not found")
}
func (failingExecutorAPI) ExecutePersistedPlan(context.Context, string) (application.Result, error) {
	return application.Result{}, errors.New("not found")
}
func (failingExecutorAPI) GetPlanEvents(context.Context, string, int) ([]consolidation.PlanEvent, error) {
	return nil, errors.New("not found")
}

func TestAssertExecutorContractDetectsFailingExecution(t *testing.T) {
	fx := NewFixture()
	plan := consolidation.Plan{
		ID:        "exec-plan",
		Scope:     fx.Scope,
		Candidate: fx.Candidate,
		Decision:  fx.Decision,
		CreatedAt: fx.Now,
	}
	executor := NewRecordingExecutor(func() time.Time { return fx.Now })
	report := AssertExecutorContract(context.Background(), failingExecutorAPI{}, executor, plan, "key")
	if report.Passed() {
		t.Fatal("executor audit passed against a deliberately failing executor")
	}
}

func TestValidateCoreRequestRejectsUnpinnedTarget(t *testing.T) {
	fx := NewFixture()
	plan := consolidation.Plan{
		ID:        "req-plan",
		Scope:     fx.Scope,
		Candidate: fx.Candidate,
		Decision:  fx.Decision,
		CreatedAt: fx.Now,
	}
	fingerprint, err := plan.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	req := core.ConsolidationRequest{
		PlanID:         plan.ID,
		Fingerprint:    fingerprint,
		IdempotencyKey: plan.ID,
		Scope:          fx.Scope,
		Candidate:      fx.Candidate,
		Action:         core.ConsolidationConflict,
		Targets: []core.ConsolidationTarget{
			{MemoryID: fx.Target.ID, Scope: fx.Scope},
		},
	}
	if err := ValidateCoreRequest(req, plan, fingerprint); err == nil {
		t.Fatal("expected unpinned target to be rejected")
	}
}
