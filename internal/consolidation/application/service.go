// Package application coordinates candidate matching, adjudication, plan
// construction, and the single atomic Core execution boundary.
package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	core "hippora/internal/core/domain"
	coreports "hippora/internal/core/ports"
	consolidation "hippora/internal/consolidation/domain"
	"hippora/internal/consolidation/lineage"
	consolidationports "hippora/internal/consolidation/ports"
)

var (
	ErrLowConfidence = errors.New("consolidation decision is below the execution confidence threshold")
	ErrUnsafeMatchSet = errors.New("matcher returned an invalid or out-of-scope memory")
	ErrPlanKeyMismatch = errors.New("consolidation plan does not belong to the supplied idempotency key")
	ErrPlanNotExecutable = errors.New("consolidation plan is not in an executable lifecycle state")
)

type Options struct {
	MatchLimit int
	MinConfidence float64
	Now func() time.Time
	PlanRepository consolidationports.PlanRepository
	ExecutionPolicy consolidationports.ExecutionPolicy
	// Lineage optionally records derived-result provenance (CON-008).
	Lineage lineage.Recorder
}

type Result struct {
	Plan consolidation.Plan
	Execution core.ConsolidationResult
}

type Service struct {
	matcher consolidationports.Matcher
	adjudicator consolidationports.Adjudicator
	executor coreports.ConsolidationExecutor
	options Options
	plans consolidationports.PlanRepository
	policy consolidationports.ExecutionPolicy
	lineage lineage.Recorder
}

func NewService(matcher consolidationports.Matcher, adjudicator consolidationports.Adjudicator, executor coreports.ConsolidationExecutor, options Options) (*Service, error) {
	if matcher == nil { return nil, errors.New("consolidation matcher is required") }
	if adjudicator == nil { return nil, errors.New("consolidation adjudicator is required") }
	if executor == nil { return nil, errors.New("Core consolidation executor is required") }
	if options.MatchLimit == 0 { options.MatchLimit = 10 }
	if options.MatchLimit < 1 || options.MatchLimit > 50 { return nil, errors.New("consolidation match limit must be within [1,50]") }
	if options.MinConfidence == 0 { options.MinConfidence = 0.7 }
	if options.MinConfidence < 0 || options.MinConfidence > 1 { return nil, errors.New("minimum consolidation confidence must be within [0,1]") }
	if options.Now == nil { options.Now = time.Now }
	return &Service{matcher:matcher, adjudicator:adjudicator, executor:executor, options:options, plans:options.PlanRepository, policy:options.ExecutionPolicy, lineage:options.Lineage}, nil
}

// Prepare runs matching and adjudication, then persists and returns an immutable
// revision-pinned Plan when a PlanRepository is configured. Re-running Prepare
// can produce a different decision and must not be used as a retry mechanism.
func (s *Service) Prepare(ctx context.Context, scope core.Scope, candidate core.MemoryCandidate, idempotencyKey string) (consolidation.Plan, error) {
	if err := s.ready(); err != nil { return consolidation.Plan{}, err }
	if err := scope.Validate(); err != nil { return consolidation.Plan{}, fmt.Errorf("invalid consolidation scope: %w", err) }
	if err := candidate.Validate(); err != nil { return consolidation.Plan{}, fmt.Errorf("invalid consolidation candidate: %w", err) }
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" { return consolidation.Plan{}, errors.New("consolidation idempotency key is required") }
	if s.plans != nil {
		existing, lookupErr := s.plans.Get(ctx, stablePlanID(idempotencyKey))
		if lookupErr == nil {
			if existing.Status != consolidation.PlanPrepared && existing.Status != consolidation.PlanApplied {
				return consolidation.Plan{}, ErrPlanNotExecutable
			}
			return existing.Plan, nil
		}
		if !errors.Is(lookupErr, consolidationports.ErrPlanNotFound) {
			return consolidation.Plan{}, fmt.Errorf("lookup existing consolidation plan: %w", lookupErr)
		}
	}

	matches, err := s.matcher.FindSimilar(ctx, consolidationports.MatchRequest{Candidate:candidate, Scope:scope, Limit:s.options.MatchLimit})
	if err != nil { return consolidation.Plan{}, fmt.Errorf("find consolidation matches: %w", err) }
	seen := make(map[core.MemoryID]struct{}, len(matches))
	safeMatches := make([]core.Memory, 0, len(matches))
	for i, memory := range matches {
		if err := memory.Validate(); err != nil { return consolidation.Plan{}, fmt.Errorf("%w: match %d: %v", ErrUnsafeMatchSet, i, err) }
		if memory.Scope != scope || memory.Status != core.MemoryActive {
			return consolidation.Plan{}, fmt.Errorf("%w: memory %q is not active in the requested scope", ErrUnsafeMatchSet, memory.ID)
		}
		if _, exists := seen[memory.ID]; exists {
			return consolidation.Plan{}, fmt.Errorf("%w: duplicate memory ID %q", ErrUnsafeMatchSet, memory.ID)
		}
		seen[memory.ID] = struct{}{}
		safeMatches = append(safeMatches, memory)
	}
	decision, err := s.adjudicator.Adjudicate(ctx, consolidationports.AdjudicationRequest{
		Candidate:candidate, Scope:scope, Candidates:safeMatches,
	})
	if err != nil { return consolidation.Plan{}, fmt.Errorf("adjudicate consolidation candidate: %w", err) }
	if err := decision.Validate(scope); err != nil { return consolidation.Plan{}, fmt.Errorf("invalid consolidation decision: %w", err) }
	if decision.Confidence < s.options.MinConfidence {
		return consolidation.Plan{}, fmt.Errorf("%w: got %.4f, require %.4f", ErrLowConfidence, decision.Confidence, s.options.MinConfidence)
	}

	plan := consolidation.Plan{
		ID: stablePlanID(idempotencyKey), Scope:scope, Candidate:candidate,
		Decision:decision, CreatedAt:s.options.Now().UTC(),
	}
	if err := plan.Validate(); err != nil { return consolidation.Plan{}, fmt.Errorf("validate consolidation plan: %w", err) }
	if s.plans != nil {
		record, err := consolidation.NewPreparedPlanRecord(plan, plan.CreatedAt)
		if err != nil { return consolidation.Plan{}, fmt.Errorf("create consolidation plan record: %w", err) }
		if err := s.plans.SavePrepared(ctx, record); err != nil { return consolidation.Plan{}, fmt.Errorf("persist prepared consolidation plan: %w", err) }
	}
	return plan,nil
}

// ExecutePlan applies an already-prepared Plan through Core's atomic execution
// boundary. Retrying this method with the same Plan and key preserves the exact
// fingerprint required by Core's idempotency ledger and vector repair path.
func (s *Service) ExecutePlan(ctx context.Context, plan consolidation.Plan, idempotencyKey string) (Result,error) {
	if err:=s.ready(); err!=nil { return Result{},err }
	idempotencyKey=strings.TrimSpace(idempotencyKey)
	if idempotencyKey=="" { return Result{},errors.New("consolidation idempotency key is required") }
	if plan.ID!=stablePlanID(idempotencyKey) && plan.ID!=idempotencyKey { return Result{},ErrPlanKeyMismatch }
	if err:=plan.Validate(); err!=nil { return Result{},fmt.Errorf("validate consolidation plan: %w",err) }
	var stored consolidation.PlanRecord
	var err error
	if s.plans != nil {
		stored, err = s.plans.Get(ctx, plan.ID)
		if err != nil { return Result{}, fmt.Errorf("load persisted consolidation plan: %w", err) }
		storedFingerprint, fingerprintErr := stored.Plan.Fingerprint()
		submittedFingerprint, submittedErr := plan.Fingerprint()
		if fingerprintErr != nil || submittedErr != nil || storedFingerprint != submittedFingerprint {
			return Result{}, errors.New("submitted consolidation plan differs from persisted immutable plan")
		}
		if stored.Status != consolidation.PlanPrepared && stored.Status != consolidation.PlanApplied {
			return Result{}, ErrPlanNotExecutable
		}
		policy := s.policy
		if policy == nil { policy = consolidationports.AllowPreparedExecution{} }
		if err := policy.AuthorizeExecution(ctx, stored); err != nil { return Result{}, fmt.Errorf("consolidation execution policy denied plan: %w", err) }
	}
	fingerprint,err:=plan.Fingerprint()
	if err!=nil { return Result{},fmt.Errorf("fingerprint consolidation plan: %w",err) }

	decision:=plan.Decision
	request:=core.ConsolidationRequest{
		PlanID:plan.ID,Fingerprint:fingerprint,IdempotencyKey:plan.ID,
		Scope:plan.Scope,Candidate:plan.Candidate,Action:toCoreAction(decision.Action),
		SurvivorID:decision.SurvivorID,
	}
	for _,target:=range decision.Targets {
		request.Targets=append(request.Targets,core.ConsolidationTarget{
			MemoryID:target.MemoryID,Scope:target.Scope,ExpectedUpdatedAt:target.UpdatedAt,
		})
	}
	if decision.Proposed!=nil { proposed:=*decision.Proposed; request.Proposed=&proposed }
	for _,relation:=range decision.Relations {
		request.Relations=append(request.Relations,core.ConsolidationRelation{
			TargetID:relation.TargetID,Type:relation.Type,Weight:relation.Weight,
		})
	}
	execution,err:=s.executor.ExecuteConsolidation(ctx,request)
	if err!=nil {
		if s.plans != nil { _ = s.plans.AppendEvent(ctx, consolidation.PlanEvent{PlanID:plan.ID,Type:consolidation.PlanEventExecutionFailed,Reason:err.Error(),OccurredAt:s.options.Now().UTC()}) }
		if s.plans != nil && stored.Status == consolidation.PlanPrepared &&
			(errors.Is(err, coreports.ErrStaleConsolidationPlan) || errors.Is(err, coreports.ErrConsolidationTargetUnavailable)) {
			if _, transitionErr := s.plans.Transition(ctx, plan.ID, consolidation.PlanPrepared, consolidation.PlanStale, err.Error(), s.options.Now().UTC()); transitionErr != nil {
				return Result{Plan:plan}, fmt.Errorf("execution rejected stale plan and lifecycle transition also failed: %w (transition: %v)", err, transitionErr)
			}
		}
		return Result{Plan:plan},fmt.Errorf("execute consolidation plan %q: %w",plan.ID,err)
	}
	if err:=execution.Validate();err!=nil { return Result{Plan:plan},fmt.Errorf("Core returned invalid consolidation result: %w",err) }
	if execution.PlanID!=plan.ID || execution.Fingerprint!=fingerprint {
		return Result{Plan:plan},errors.New("Core consolidation result does not match submitted plan")
	}
	if s.plans != nil && stored.Status == consolidation.PlanPrepared &&
		(execution.Status == core.ConsolidationApplied || execution.Status == core.ConsolidationNoChange) {
		if _, err := s.plans.Transition(ctx, plan.ID, consolidation.PlanPrepared, consolidation.PlanApplied, "", execution.AppliedAt); err != nil {
			return Result{Plan:plan,Execution:execution}, fmt.Errorf("Core execution completed but plan lifecycle update failed; replay the same plan to reconcile: %w", err)
		}
	}
	if s.lineage != nil && execution.Status == core.ConsolidationApplied && execution.ResultMemoryID!="" {
		sources:=make([]core.MemoryID,0,len(decision.Targets))
		for _,target:=range decision.Targets { sources=append(sources,target.MemoryID) }
		record,err:=lineage.Build(plan.ID,fingerprint,string(decision.Action),execution.ResultMemoryID,sources,execution.AppliedAt.Format("2006-01-02T15:04:05.999999999Z07:00"))
		if err!=nil { return Result{Plan:plan,Execution:execution}, fmt.Errorf("build lineage record: %w",err) }
		if err:=s.lineage.Append(ctx,record); err!=nil { return Result{Plan:plan,Execution:execution}, fmt.Errorf("record lineage: %w",err) }
	}
	return Result{Plan:plan,Execution:execution},nil
}

// ExecutePersistedPlan resumes a durable plan by ID after process restart.
// Core idempotency uses the stable Plan ID, so the original caller key is not
// required or persisted. Recovery is always explicit; startup never executes.
func (s *Service) ExecutePersistedPlan(ctx context.Context, planID string) (Result,error) {
	if err := s.ready(); err != nil { return Result{},err }
	if s.plans == nil { return Result{},errors.New("consolidation plan repository is not configured") }
	record, err := s.plans.Get(ctx,planID)
	if err != nil { return Result{},err }
	if err := s.plans.AppendEvent(ctx,consolidation.PlanEvent{PlanID:planID,Type:consolidation.PlanEventRecoveryAttempted,OccurredAt:s.options.Now().UTC()}); err != nil {
		return Result{},fmt.Errorf("record consolidation recovery attempt: %w",err)
	}
	return s.ExecutePlan(ctx,record.Plan,planID)
}

func (s *Service) ListPlans(ctx context.Context, filter consolidation.PlanListFilter) ([]consolidation.PlanRecord,error) {
	if err := s.ready(); err != nil { return nil,err }
	if s.plans == nil { return nil,errors.New("consolidation plan repository is not configured") }
	return s.plans.List(ctx,filter)
}

func (s *Service) ListRecoverablePlans(ctx context.Context, limit int) ([]consolidation.PlanRecord,error) {
	if err := s.ready(); err != nil { return nil,err }
	recovery, ok := s.plans.(consolidationports.PlanRecovery)
	if !ok { return nil,errors.New("consolidation plan recovery is not supported by repository") }
	return recovery.ListRecoverablePlans(ctx,limit)
}

func (s *Service) GetPlanEvents(ctx context.Context, planID string, limit int) ([]consolidation.PlanEvent,error) {
	if err := s.ready(); err != nil { return nil,err }
	if s.plans == nil { return nil,errors.New("consolidation plan repository is not configured") }
	if _,err := s.plans.Get(ctx,planID); err != nil { return nil,err }
	return s.plans.Events(ctx,planID,limit)
}

// Consolidate is the one-shot convenience API. For retries, retain the Plan
// from the returned Result and call ExecutePlan rather than preparing again.
func (s *Service) Consolidate(ctx context.Context,scope core.Scope,candidate core.MemoryCandidate,idempotencyKey string)(Result,error) {
	plan,err:=s.Prepare(ctx,scope,candidate,idempotencyKey)
	if err!=nil { return Result{},err }
	return s.ExecutePlan(ctx,plan,idempotencyKey)
}

// GetPlan loads a durable immutable plan and its current lifecycle metadata.
func (s *Service) GetPlan(ctx context.Context, planID string) (consolidation.PlanRecord, error) {
	if err := s.ready(); err != nil { return consolidation.PlanRecord{}, err }
	if s.plans == nil { return consolidation.PlanRecord{}, errors.New("consolidation plan repository is not configured") }
	return s.plans.Get(ctx, planID)
}

// ApprovePlan records an explicit human approval. Approval does not execute
// the plan; execution remains a separate operation guarded by ExecutionPolicy.
func (s *Service) ApprovePlan(ctx context.Context, planID, actor string) (consolidation.PlanRecord, error) {
	if err := s.ready(); err != nil { return consolidation.PlanRecord{}, err }
	if s.plans == nil { return consolidation.PlanRecord{}, errors.New("consolidation plan repository is not configured") }
	return s.plans.Approve(ctx, planID, actor, s.options.Now().UTC())
}

// RejectPlan records an explicit human rejection. Rejection is terminal.
func (s *Service) RejectPlan(ctx context.Context, planID, reason string) (consolidation.PlanRecord, error) {
	if err := s.ready(); err != nil { return consolidation.PlanRecord{}, err }
	if s.plans == nil { return consolidation.PlanRecord{}, errors.New("consolidation plan repository is not configured") }
	if strings.TrimSpace(reason) == "" { return consolidation.PlanRecord{}, errors.New("plan rejection reason is required") }
	return s.plans.Transition(ctx, planID, consolidation.PlanPrepared, consolidation.PlanRejected, reason, s.options.Now().UTC())
}

// MarkPlanStale explicitly invalidates a prepared plan after its snapshots or
// source context are known to be obsolete. Stale plans cannot be executed.
func (s *Service) MarkPlanStale(ctx context.Context, planID, reason string) (consolidation.PlanRecord, error) {
	if err := s.ready(); err != nil { return consolidation.PlanRecord{}, err }
	if s.plans == nil { return consolidation.PlanRecord{}, errors.New("consolidation plan repository is not configured") }
	return s.plans.Transition(ctx, planID, consolidation.PlanPrepared, consolidation.PlanStale, reason, s.options.Now().UTC())
}

func (s *Service) ready() error {
	if s==nil || s.matcher==nil || s.adjudicator==nil || s.executor==nil {
		return errors.New("consolidation application is not configured")
	}
	return nil
}

func stablePlanID(key string) string {
	sum:=sha256.Sum256([]byte(key))
	return "consolidation-"+hex.EncodeToString(sum[:16])
}

func toCoreAction(action consolidation.Action) core.ConsolidationAction {
	switch action {
	case consolidation.ActionCreate:return core.ConsolidationCreate
	case consolidation.ActionUpdate:return core.ConsolidationUpdate
	case consolidation.ActionMerge:return core.ConsolidationMerge
	case consolidation.ActionRelate:return core.ConsolidationRelate
	case consolidation.ActionNoop:return core.ConsolidationNoop
	case consolidation.ActionConflict:return core.ConsolidationConflict
	default:return ""
	}
}
