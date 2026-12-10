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
	consolidationports "hippora/internal/consolidation/ports"
)

var (
	ErrLowConfidence = errors.New("consolidation decision is below the execution confidence threshold")
	ErrUnsafeMatchSet = errors.New("matcher returned an invalid or out-of-scope memory")
)

type Options struct {
	MatchLimit int
	MinConfidence float64
	Now func() time.Time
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
	return &Service{matcher:matcher, adjudicator:adjudicator, executor:executor, options:options}, nil
}

// Consolidate runs one complete synchronous cycle. The idempotency key also
// determines a stable Plan ID, so retrying the same request can reach Core's
// ledger replay path even though a fresh Plan envelope is constructed.
func (s *Service) Consolidate(ctx context.Context, scope core.Scope, candidate core.MemoryCandidate, idempotencyKey string) (Result, error) {
	if s == nil || s.matcher == nil || s.adjudicator == nil || s.executor == nil {
		return Result{}, errors.New("consolidation application is not configured")
	}
	if err := scope.Validate(); err != nil { return Result{}, fmt.Errorf("invalid consolidation scope: %w", err) }
	if err := candidate.Validate(); err != nil { return Result{}, fmt.Errorf("invalid consolidation candidate: %w", err) }
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" { return Result{}, errors.New("consolidation idempotency key is required") }

	matches, err := s.matcher.FindSimilar(ctx, consolidationports.MatchRequest{Candidate:candidate, Scope:scope, Limit:s.options.MatchLimit})
	if err != nil { return Result{}, fmt.Errorf("find consolidation matches: %w", err) }
	seen := make(map[core.MemoryID]struct{}, len(matches))
	safeMatches := make([]core.Memory, 0, len(matches))
	for i, memory := range matches {
		if err := memory.Validate(); err != nil { return Result{}, fmt.Errorf("%w: match %d: %v", ErrUnsafeMatchSet, i, err) }
		if memory.Scope != scope || memory.Status != core.MemoryActive {
			return Result{}, fmt.Errorf("%w: memory %q is not active in the requested scope", ErrUnsafeMatchSet, memory.ID)
		}
		if _, exists := seen[memory.ID]; exists {
			return Result{}, fmt.Errorf("%w: duplicate memory ID %q", ErrUnsafeMatchSet, memory.ID)
		}
		seen[memory.ID] = struct{}{}
		safeMatches = append(safeMatches, memory)
	}
	decision, err := s.adjudicator.Adjudicate(ctx, consolidationports.AdjudicationRequest{
		Candidate:candidate, Scope:scope, Candidates:safeMatches,
	})
	if err != nil { return Result{}, fmt.Errorf("adjudicate consolidation candidate: %w", err) }
	if err := decision.Validate(scope); err != nil { return Result{}, fmt.Errorf("invalid consolidation decision: %w", err) }
	if decision.Confidence < s.options.MinConfidence {
		return Result{}, fmt.Errorf("%w: got %.4f, require %.4f", ErrLowConfidence, decision.Confidence, s.options.MinConfidence)
	}

	plan := consolidation.Plan{
		ID: stablePlanID(idempotencyKey), Scope:scope, Candidate:candidate,
		Decision:decision, CreatedAt:s.options.Now().UTC(),
	}
	if err := plan.Validate(); err != nil { return Result{}, fmt.Errorf("validate consolidation plan: %w", err) }
	fingerprint, err := plan.Fingerprint()
	if err != nil { return Result{}, fmt.Errorf("fingerprint consolidation plan: %w", err) }

	request := core.ConsolidationRequest{
		PlanID:plan.ID, Fingerprint:fingerprint, IdempotencyKey:idempotencyKey,
		Scope:plan.Scope, Candidate:plan.Candidate,
		Action:toCoreAction(decision.Action),
		SurvivorID:decision.SurvivorID,
	}
	for _, target := range decision.Targets {
		request.Targets = append(request.Targets, core.ConsolidationTarget{
			MemoryID:target.MemoryID, Scope:target.Scope, ExpectedUpdatedAt:target.UpdatedAt,
		})
	}
	if decision.Proposed != nil {
		proposed := *decision.Proposed
		request.Proposed = &proposed
	}
	for _, relation := range decision.Relations {
		request.Relations = append(request.Relations, core.ConsolidationRelation{
			TargetID:relation.TargetID, Type:relation.Type, Weight:relation.Weight,
		})
	}
	execution, err := s.executor.ExecuteConsolidation(ctx, request)
	if err != nil { return Result{Plan:plan}, fmt.Errorf("execute consolidation plan %q: %w", plan.ID, err) }
	if err := execution.Validate(); err != nil { return Result{Plan:plan}, fmt.Errorf("Core returned invalid consolidation result: %w", err) }
	if execution.PlanID != plan.ID || execution.Fingerprint != fingerprint {
		return Result{Plan:plan}, errors.New("Core consolidation result does not match submitted plan")
	}
	return Result{Plan:plan, Execution:execution}, nil
}

func stablePlanID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "consolidation-" + hex.EncodeToString(sum[:16])
}

func toCoreAction(action consolidation.Action) core.ConsolidationAction {
	switch action {
	case consolidation.ActionCreate: return core.ConsolidationCreate
	case consolidation.ActionUpdate: return core.ConsolidationUpdate
	case consolidation.ActionMerge: return core.ConsolidationMerge
	case consolidation.ActionRelate: return core.ConsolidationRelate
	case consolidation.ActionNoop: return core.ConsolidationNoop
	case consolidation.ActionConflict: return core.ConsolidationConflict
	default: return ""
	}
}
