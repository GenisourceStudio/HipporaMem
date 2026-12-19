// Package audit verifies the CON-001 (Consolidation Planner) and CON-002
// (Consolidation Executor) contracts against a real application.Service.
//
// The package deliberately does not modify the Service. Instead it provides
// deterministic fakes for the Matcher/Adjudicator/Core boundary, a recording
// Core executor with an idempotency ledger, and assertion helpers that drive
// the public Service API. The helpers are reusable by other callers that want
// to assert the same invariants in their own tests.
package audit

import (
	"context"
	"fmt"
	"sync"
	"time"

	"hippora/internal/consolidation/adapters/sqliteplan"
	"hippora/internal/consolidation/application"
	consolidation "hippora/internal/consolidation/domain"
	consolidationports "hippora/internal/consolidation/ports"
	core "hippora/internal/core/domain"
	coreports "hippora/internal/core/ports"
)

// Fixture is a deterministic, valid consolidation scenario. Every timestamp
// is fixed so fingerprints and plan IDs are reproducible across runs.
type Fixture struct {
	Scope     core.Scope
	Candidate core.MemoryCandidate
	Target    core.Memory
	Decision  consolidation.Decision
	Now       time.Time
}

// NewFixture builds an "update" scenario with one revision-pinned target.
func NewFixture() Fixture {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	candidate := core.MemoryCandidate{
		Type:       "project_fact",
		Content:    "HipporaMem uses SQLite WAL",
		Confidence: 0.95,
		Importance: 0.8,
	}
	target := core.Memory{
		ID:         "mem-audit-1",
		Type:       "project_fact",
		Content:    "HipporaMem uses SQLite",
		Scope:      scope,
		Importance: 0.7,
		Confidence: 0.9,
		Status:     core.MemoryActive,
		CreatedAt:  now.Add(-time.Hour),
		UpdatedAt:  now.Add(-time.Hour),
	}
	proposed := core.MemoryCandidate{
		Type:       "project_fact",
		Content:    "HipporaMem uses SQLite in WAL mode",
		Confidence: 0.96,
		Importance: 0.85,
	}
	decision := consolidation.Decision{
		Action: consolidation.ActionUpdate,
		Targets: []consolidation.TargetSnapshot{
			{MemoryID: target.ID, Scope: scope, UpdatedAt: target.UpdatedAt},
		},
		Proposed:   &proposed,
		Confidence: 0.92,
		Rationale:  "Pins the exact target revision before adding a durability detail.",
	}
	return Fixture{Scope: scope, Candidate: candidate, Target: target, Decision: decision, Now: now}
}

// recordingMatcher is a deterministic coreports.Matcher substitute.
type recordingMatcher struct {
	memories []core.Memory
}

func (m *recordingMatcher) FindSimilar(context.Context, consolidationports.MatchRequest) ([]core.Memory, error) {
	return append([]core.Memory(nil), m.memories...), nil
}

// recordingAdjudicator is a deterministic coreports.Adjudicator substitute.
type recordingAdjudicator struct {
	decision consolidation.Decision
}

func (a *recordingAdjudicator) Adjudicate(context.Context, consolidationports.AdjudicationRequest) (consolidation.Decision, error) {
	return a.decision, nil
}

// RecordingExecutor implements the Core consolidation boundary while keeping
// every request for inspection. It enforces idempotency with an in-memory
// ledger keyed by (idempotency key, fingerprint) and can be told to fail with
// a specific Core error to exercise stale-plan recovery.
type RecordingExecutor struct {
	mu       sync.Mutex
	requests []core.ConsolidationRequest
	ledger   map[string]core.ConsolidationResult
	failWith error
	now      func() time.Time
}

func NewRecordingExecutor(now func() time.Time) *RecordingExecutor {
	return &RecordingExecutor{ledger: make(map[string]core.ConsolidationResult), now: now}
}

func (e *RecordingExecutor) ExecuteConsolidation(_ context.Context, req core.ConsolidationRequest) (core.ConsolidationResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests = append(e.requests, req)
	if e.failWith != nil {
		return core.ConsolidationResult{}, e.failWith
	}
	key := req.IdempotencyKey + "\x00" + req.Fingerprint
	if existing, ok := e.ledger[key]; ok {
		return existing, nil
	}
	appliedAt := time.Time{}
	if e.now != nil {
		appliedAt = e.now().UTC()
	}
	result := core.ConsolidationResult{
		PlanID:         req.PlanID,
		Fingerprint:    req.Fingerprint,
		Status:         core.ConsolidationApplied,
		ResultMemoryID: "mem-audit-derived",
		AppliedAt:      appliedAt,
	}
	e.ledger[key] = result
	return result, nil
}

// SetFailure makes every subsequent call fail with err until cleared.
func (e *RecordingExecutor) SetFailure(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.failWith = err
}

func (e *RecordingExecutor) RequestCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.requests)
}

func (e *RecordingExecutor) Requests() []core.ConsolidationRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]core.ConsolidationRequest(nil), e.requests...)
}

var _ coreports.ConsolidationExecutor = (*RecordingExecutor)(nil)

// Harness wires a real application.Service to a real SQLite plan repository
// and the deterministic fakes above. Callers supply their own temporary
// database path so no global state is shared between audits.
type Harness struct {
	Service    *application.Service
	Executor   *RecordingExecutor
	Repository *sqliteplan.Repository
	Fixture    Fixture
}

// NewHarness constructs a Service with an explicit ExecutionPolicy. Passing nil
// selects the Service default (AllowPreparedExecution).
func NewHarness(dbPath string, policy consolidationports.ExecutionPolicy) (*Harness, error) {
	fx := NewFixture()
	repository, err := sqliteplan.Open(context.Background(), dbPath)
	if err != nil {
		return nil, fmt.Errorf("open audit plan repository: %w", err)
	}
	executor := NewRecordingExecutor(func() time.Time { return fx.Now })
	service, err := application.NewService(
		&recordingMatcher{memories: []core.Memory{fx.Target}},
		&recordingAdjudicator{decision: fx.Decision},
		executor,
		application.Options{
			MatchLimit:      8,
			MinConfidence:   0.7,
			Now:             func() time.Time { return fx.Now },
			PlanRepository:  repository,
			ExecutionPolicy: policy,
		},
	)
	if err != nil {
		_ = repository.Close()
		return nil, fmt.Errorf("build audit consolidation service: %w", err)
	}
	return &Harness{Service: service, Executor: executor, Repository: repository, Fixture: fx}, nil
}

func (h *Harness) Close() error {
	if h == nil || h.Repository == nil {
		return nil
	}
	return h.Repository.Close()
}

// ValidateCoreRequest applies Core's own request validation and the additional
// boundary invariants the consolidation Service must uphold before a plan is
// allowed to cross into Core. It is the missing pre-flight guard the audit
// uses to prove that plans are revision-pinned and idempotency-stable.
func ValidateCoreRequest(req core.ConsolidationRequest, plan consolidation.Plan, fingerprint string) error {
	if err := req.Validate(); err != nil {
		return fmt.Errorf("Core request is invalid: %w", err)
	}
	if req.PlanID != plan.ID {
		return fmt.Errorf("Core request plan ID %q does not match plan %q", req.PlanID, plan.ID)
	}
	if req.IdempotencyKey != plan.ID {
		return fmt.Errorf("Core idempotency key %q does not match stable plan ID %q", req.IdempotencyKey, plan.ID)
	}
	if req.Fingerprint != fingerprint {
		return fmt.Errorf("Core fingerprint %q does not match plan fingerprint %q", req.Fingerprint, fingerprint)
	}
	for _, target := range req.Targets {
		if target.ExpectedUpdatedAt.IsZero() {
			return fmt.Errorf("target %q crossed the Core boundary without a revision pin", target.MemoryID)
		}
	}
	return nil
}
