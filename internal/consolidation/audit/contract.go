package audit

import (
	"context"
	"errors"
	"fmt"

	"hippora/internal/consolidation/application"
	consolidation "hippora/internal/consolidation/domain"
	consolidationports "hippora/internal/consolidation/ports"
	core "hippora/internal/core/domain"
	coreports "hippora/internal/core/ports"
)

// PlannerAPI is the slice of the Service used by the CON-001 audit. It is an
// interface so the assertions can also be exercised against deliberately
// broken implementations in tests (proving the checks are not vacuous).
type PlannerAPI interface {
	Prepare(context.Context, core.Scope, core.MemoryCandidate, string) (consolidation.Plan, error)
	GetPlan(context.Context, string) (consolidation.PlanRecord, error)
}

// ExecutorAPI is the slice of the Service used by the CON-002 audit.
type ExecutorAPI interface {
	ExecutePlan(context.Context, consolidation.Plan, string) (application.Result, error)
	GetPlan(context.Context, string) (consolidation.PlanRecord, error)
	ApprovePlan(context.Context, string, string) (consolidation.PlanRecord, error)
	ExecutePersistedPlan(context.Context, string) (application.Result, error)
	GetPlanEvents(context.Context, string, int) ([]consolidation.PlanEvent, error)
}

// Finding is the result of one contract check.
type Finding struct {
	Check  string
	OK     bool
	Detail string
}

func (f Finding) String() string {
	status := "PASS"
	if !f.OK {
		status = "FAIL"
	}
	return fmt.Sprintf("[%s] %s: %s", status, f.Check, f.Detail)
}

// Report collects findings from one or more contract assertions.
type Report struct {
	Findings []Finding `json:"findings"`
}

func (r *Report) add(check string, ok bool, format string, args ...any) {
	r.Findings = append(r.Findings, Finding{Check: check, OK: ok, Detail: fmt.Sprintf(format, args...)})
}

func (r Report) Passed() bool {
	for _, finding := range r.Findings {
		if !finding.OK {
			return false
		}
	}
	return len(r.Findings) > 0
}

func (r Report) Failures() []Finding {
	out := make([]Finding, 0)
	for _, finding := range r.Findings {
		if !finding.OK {
			out = append(out, finding)
		}
	}
	return out
}

// AssertPlannerContract drives the public Service API and verifies that the
// planner produces immutable, fingerprinted plans: preparation is idempotent
// for a key, the fingerprint is stable under target/relation reordering,
// sensitive to semantic changes, and the persisted plan matches the returned
// envelope.
func AssertPlannerContract(ctx context.Context, api PlannerAPI, fx Fixture, key string) Report {
	var report Report

	first, err := api.Prepare(ctx, fx.Scope, fx.Candidate, key)
	if err != nil {
		report.add("prepare-returns-valid-plan", false, "Prepare failed: %v", err)
		return report
	}
	if err := first.Validate(); err != nil {
		report.add("prepare-returns-valid-plan", false, "plan does not validate: %v", err)
	} else {
		report.add("prepare-returns-valid-plan", true, "plan %q validates", first.ID)
	}

	second, err := api.Prepare(ctx, fx.Scope, fx.Candidate, key)
	if err != nil {
		report.add("prepare-is-key-idempotent", false, "second Prepare failed: %v", err)
	} else {
		report.add("prepare-is-key-idempotent",
			first.ID == second.ID && first.CreatedAt.Equal(second.CreatedAt),
			"first=(%s,%s) second=(%s,%s)", first.ID, first.CreatedAt, second.ID, second.CreatedAt)
	}

	firstFingerprint, firstErr := first.Fingerprint()
	secondFingerprint, secondErr := second.Fingerprint()
	stableFingerprint := firstErr == nil && secondErr == nil && firstFingerprint != "" && firstFingerprint == secondFingerprint
	report.add("fingerprint-is-stable", stableFingerprint,
		"first=%q second=%q err=(%v,%v)", firstFingerprint, secondFingerprint, firstErr, secondErr)

	base, changed, reordered := fingerprintVariants(fx)
	baseFingerprint, baseErr := base.Fingerprint()
	changedFingerprint, changedErr := changed.Fingerprint()
	reorderedFingerprint, reorderedErr := reordered.Fingerprint()
	orderInvariant := baseErr == nil && reorderedErr == nil && baseFingerprint == reorderedFingerprint
	report.add("fingerprint-is-order-invariant", orderInvariant,
		"base=%q reordered=%q err=(%v,%v)", baseFingerprint, reorderedFingerprint, baseErr, reorderedErr)
	semanticSensitive := baseErr == nil && changedErr == nil && baseFingerprint != changedFingerprint
	report.add("fingerprint-is-semantic-sensitive", semanticSensitive,
		"base=%q changed=%q err=(%v,%v)", baseFingerprint, changedFingerprint, baseErr, changedErr)

	record, err := api.GetPlan(ctx, first.ID)
	if err != nil {
		report.add("stored-plan-is-immutable", false, "GetPlan failed: %v", err)
		return report
	}
	storedFingerprint, storedErr := record.Plan.Fingerprint()
	immutable := record.Plan.ID == first.ID &&
		record.Status == consolidation.PlanPrepared &&
		storedErr == nil && storedFingerprint == firstFingerprint
	if immutable {
		// Mutating the caller's copy must not change the stored envelope.
		mutated := first
		if len(mutated.Decision.Targets) > 0 {
			mutated.Decision.Targets = append([]consolidation.TargetSnapshot(nil), mutated.Decision.Targets...)
			mutated.Decision.Targets[0].MemoryID = "mem-tampered"
		}
		mutated.Candidate.Content = "tampered content"
		reloaded, reloadErr := api.Prepare(ctx, fx.Scope, fx.Candidate, key)
		if reloadErr != nil {
			immutable = false
			report.add("stored-plan-is-immutable", false, "re-Prepare after local mutation failed: %v", reloadErr)
			return report
		}
		reloadedFingerprint, reloadFingerprintErr := reloaded.Fingerprint()
		immutable = reloadFingerprintErr == nil && reloadedFingerprint == storedFingerprint
	}
	report.add("stored-plan-is-immutable", immutable,
		"stored fingerprint=%q status=%s", storedFingerprint, record.Status)

	return report
}

// fingerprintVariants builds a multi-target plan and two variants used to
// assert order invariance and semantic sensitivity of the fingerprint.
func fingerprintVariants(fx Fixture) (base, semanticChange, reordered consolidation.Plan) {
	base = consolidation.Plan{
		ID:        "audit-fingerprint-plan",
		Scope:     fx.Scope,
		Candidate: fx.Candidate,
		CreatedAt: fx.Now,
		Decision: consolidation.Decision{
			Action:     consolidation.ActionRelate,
			Confidence: 0.9,
			Targets: []consolidation.TargetSnapshot{
				{MemoryID: "mem-fp-1", Scope: fx.Scope, UpdatedAt: fx.Now},
				{MemoryID: "mem-fp-2", Scope: fx.Scope, UpdatedAt: fx.Now},
			},
			Relations: []consolidation.RelationProposal{
				{TargetID: "mem-fp-1", Type: core.RelationRelatedTo, Weight: 0.4},
				{TargetID: "mem-fp-2", Type: core.RelationRelatedTo, Weight: 0.6},
			},
		},
	}
	semanticChange = base
	semanticChange.Candidate = fx.Candidate
	semanticChange.Candidate.Content = fx.Candidate.Content + " (changed)"
	reordered = base
	reordered.Decision.Targets = []consolidation.TargetSnapshot{
		base.Decision.Targets[1], base.Decision.Targets[0],
	}
	reordered.Decision.Relations = []consolidation.RelationProposal{
		base.Decision.Relations[1], base.Decision.Relations[0],
	}
	return base, semanticChange, reordered
}

// AssertExecutorContract verifies that execution crosses the Core boundary
// with a valid, revision-pinned, idempotency-stable request and that the plan
// lifecycle reaches applied atomically. Replaying the same plan must not
// produce a different fingerprint or a second canonical mutation.
func AssertExecutorContract(ctx context.Context, api ExecutorAPI, executor *RecordingExecutor, plan consolidation.Plan, key string) Report {
	var report Report
	fingerprint, err := plan.Fingerprint()
	if err != nil {
		report.add("fingerprint-computable", false, "plan fingerprint failed: %v", err)
		return report
	}
	before := executor.RequestCount()

	first, err := api.ExecutePlan(ctx, plan, key)
	if err != nil {
		report.add("execute-succeeds", false, "first ExecutePlan failed: %v", err)
		return report
	}
	report.add("execute-succeeds",
		first.Execution.PlanID == plan.ID && first.Execution.Fingerprint == fingerprint,
		"result plan=%q fingerprint=%q", first.Execution.PlanID, first.Execution.Fingerprint)

	requests := executor.Requests()
	validRequests := len(requests) == before+1
	for i, req := range requests {
		if err := ValidateCoreRequest(req, plan, fingerprint); err != nil {
			validRequests = false
			report.add("core-request-valid", false, "request %d: %v", i, err)
			break
		}
	}
	if validRequests {
		report.add("core-request-valid", true, "%d request(s) valid and revision-pinned", len(requests)-before)
	}

	second, err := api.ExecutePlan(ctx, plan, key)
	if err != nil {
		report.add("execute-is-idempotent", false, "replay failed: %v", err)
	} else {
		replayRequests := executor.Requests()
		idempotent := second.Execution.Fingerprint == first.Execution.Fingerprint &&
			second.Execution.PlanID == first.Execution.PlanID &&
			len(replayRequests) == before+2
		if idempotent {
			for _, req := range replayRequests {
				if req.IdempotencyKey != plan.ID || req.Fingerprint != fingerprint {
					idempotent = false
					break
				}
			}
		}
		report.add("execute-is-idempotent", idempotent,
			"fingerprints=(%q,%q) core-calls=%d", first.Execution.Fingerprint, second.Execution.Fingerprint, len(replayRequests)-before)
	}

	record, err := api.GetPlan(ctx, plan.ID)
	if err != nil {
		report.add("lifecycle-is-atomic", false, "GetPlan failed: %v", err)
		return report
	}
	storedFingerprint, fingerprintErr := record.Plan.Fingerprint()
	atomic := record.Status == consolidation.PlanApplied &&
		record.AppliedAt != nil && !record.AppliedAt.IsZero() &&
		fingerprintErr == nil && storedFingerprint == fingerprint
	report.add("lifecycle-is-atomic", atomic,
		"status=%s applied_at=%v stored_fingerprint=%q", record.Status, record.AppliedAt, storedFingerprint)

	return report
}

// AssertApprovalGate verifies that a human-approval policy blocks execution
// before approval and that approval is recorded before Core is reached.
func AssertApprovalGate(ctx context.Context, api ExecutorAPI, executor *RecordingExecutor, plan consolidation.Plan, key string) Report {
	var report Report
	before := executor.RequestCount()

	_, err := api.ExecutePlan(ctx, plan, key)
	blocked := errors.Is(err, consolidationports.ErrApprovalRequired)
	report.add("approval-required", blocked, "unapproved execution error=%v", err)
	report.add("core-unreached-before-approval", executor.RequestCount() == before,
		"core calls before approval=%d", executor.RequestCount()-before)

	if _, err := api.ApprovePlan(ctx, plan.ID, "audit-reviewer"); err != nil {
		report.add("approval-then-execute", false, "ApprovePlan failed: %v", err)
		return report
	}
	if _, err := api.ExecutePlan(ctx, plan, key); err != nil {
		report.add("approval-then-execute", false, "approved execution failed: %v", err)
		return report
	}
	record, err := api.GetPlan(ctx, plan.ID)
	if err != nil {
		report.add("approval-then-execute", false, "GetPlan after approval failed: %v", err)
		return report
	}
	approved := record.Status == consolidation.PlanApplied &&
		record.ApprovedBy == "audit-reviewer" && record.ApprovedAt != nil
	report.add("approval-then-execute", approved,
		"status=%s approver=%q", record.Status, record.ApprovedBy)
	return report
}

// AssertStalePlanRecovery verifies that a stale revision rejection from Core
// propagates, moves the plan to the stale state, is audited, and cannot be
// re-executed.
func AssertStalePlanRecovery(ctx context.Context, api ExecutorAPI, executor *RecordingExecutor, plan consolidation.Plan, key string) Report {
	var report Report
	executor.SetFailure(coreports.ErrStaleConsolidationPlan)
	defer executor.SetFailure(nil)
	before := executor.RequestCount()

	_, err := api.ExecutePlan(ctx, plan, key)
	report.add("stale-error-propagated", errors.Is(err, coreports.ErrStaleConsolidationPlan),
		"execution error=%v", err)

	record, err := api.GetPlan(ctx, plan.ID)
	if err != nil {
		report.add("plan-marked-stale", false, "GetPlan failed: %v", err)
		return report
	}
	report.add("plan-marked-stale", record.Status == consolidation.PlanStale,
		"status=%s", record.Status)

	_, err = api.ExecutePlan(ctx, plan, key)
	rejected := errors.Is(err, application.ErrPlanNotExecutable)
	report.add("stale-plan-not-executable", rejected,
		"re-execution error=%v core calls after stale=%d", err, executor.RequestCount()-before)

	events, err := api.GetPlanEvents(ctx, plan.ID, 50)
	if err != nil {
		report.add("stale-recovery-audited", false, "GetPlanEvents failed: %v", err)
		return report
	}
	seenFailed, seenStale := false, false
	for _, event := range events {
		if event.Type == consolidation.PlanEventExecutionFailed {
			seenFailed = true
		}
		if event.Type == consolidation.PlanEventStale {
			seenStale = true
		}
	}
	report.add("stale-recovery-audited", seenFailed && seenStale,
		"execution_failed=%v stale=%v", seenFailed, seenStale)
	return report
}
