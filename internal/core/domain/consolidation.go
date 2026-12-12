package domain

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// ConsolidationAction is a Core-owned execution command vocabulary. It is
// deliberately independent from the Consolidation bounded context.
type ConsolidationAction string

const (
	ConsolidationCreate ConsolidationAction = "create"
	ConsolidationUpdate ConsolidationAction = "update"
	ConsolidationMerge ConsolidationAction = "merge"
	ConsolidationRelate ConsolidationAction = "relate"
	ConsolidationNoop ConsolidationAction = "noop"
	ConsolidationConflict ConsolidationAction = "conflict"
)

type ConsolidationTarget struct {
	MemoryID MemoryID
	Scope Scope
	ExpectedUpdatedAt time.Time
}

type ConsolidationRelation struct {
	TargetID MemoryID
	Type RelationType
	Weight float64
}

// ConsolidationRequest is the trusted boundary DTO accepted by Core. The
// caller supplies revision snapshots, never preloaded mutable Memory objects.
type ConsolidationRequest struct {
	PlanID string
	Fingerprint string
	IdempotencyKey string
	Scope Scope
	Candidate MemoryCandidate
	Action ConsolidationAction
	Targets []ConsolidationTarget
	SurvivorID MemoryID
	Proposed *MemoryCandidate
	Relations []ConsolidationRelation
}

type ConsolidationResultStatus string

const (
	ConsolidationApplied ConsolidationResultStatus = "applied"
	ConsolidationNoChange ConsolidationResultStatus = "no_change"
	ConsolidationNeedsReview ConsolidationResultStatus = "needs_review"
)

type ConsolidationResult struct {
	PlanID string
	Fingerprint string
	Status ConsolidationResultStatus
	ResultMemoryID MemoryID
	AppliedAt time.Time
	Reason string
}

func (r ConsolidationRequest) Validate() error {
	if r.PlanID == "" { return errors.New("consolidation plan ID is required") }
	if r.Fingerprint == "" { return errors.New("consolidation fingerprint is required") }
	if r.IdempotencyKey == "" { return errors.New("consolidation idempotency key is required") }
	if err := r.Scope.Validate(); err != nil { return fmt.Errorf("invalid consolidation scope: %w", err) }
	if err := r.Candidate.Validate(); err != nil { return fmt.Errorf("invalid consolidation candidate: %w", err) }

	targets := make(map[MemoryID]struct{}, len(r.Targets))
	for _, target := range r.Targets {
		if target.MemoryID == "" { return errors.New("consolidation target ID is required") }
		if err := target.Scope.Validate(); err != nil { return fmt.Errorf("invalid target scope: %w", err) }
		if target.Scope != r.Scope { return errors.New("consolidation target is outside request scope") }
		if target.ExpectedUpdatedAt.IsZero() { return errors.New("target expected revision timestamp is required") }
		if _, exists := targets[target.MemoryID]; exists { return fmt.Errorf("duplicate consolidation target %q", target.MemoryID) }
		targets[target.MemoryID] = struct{}{}
	}
	for _, relation := range r.Relations {
		if _, exists := targets[relation.TargetID]; !exists { return fmt.Errorf("relation target %q is not revision-pinned", relation.TargetID) }
		switch relation.Type {
		case RelationSupports, RelationContradicts, RelationSupersedes, RelationRefines, RelationDuplicates, RelationDerivedFrom, RelationRelatedTo:
		default: return fmt.Errorf("unsupported consolidation relation type %q", relation.Type)
		}
		if math.IsNaN(relation.Weight) || math.IsInf(relation.Weight, 0) || relation.Weight < 0 || relation.Weight > 1 {
			return errors.New("consolidation relation weight must be within [0,1]")
		}
	}
	if r.Proposed != nil {
		if err := r.Proposed.Validate(); err != nil { return fmt.Errorf("invalid proposed memory: %w", err) }
	}
	switch r.Action {
	case ConsolidationCreate:
		if len(r.Targets) != 0 || r.Proposed != nil || len(r.Relations) != 0 || r.SurvivorID != "" { return errors.New("create requires no targets, proposal, relations, or survivor") }
	case ConsolidationUpdate:
		if len(r.Targets) != 1 || r.Proposed == nil || len(r.Relations) != 0 || r.SurvivorID != "" { return errors.New("update requires one target and a proposal only") }
	case ConsolidationMerge:
		if len(r.Targets) < 2 || r.Proposed == nil || len(r.Relations) != 0 { return errors.New("merge requires at least two targets and a proposal") }
		if _, exists := targets[r.SurvivorID]; r.SurvivorID == "" || !exists { return errors.New("merge survivor must be one of the targets") }
	case ConsolidationRelate:
		if len(r.Targets) == 0 || len(r.Relations) == 0 || r.Proposed != nil || r.SurvivorID != "" { return errors.New("relate requires pinned targets and relations only") }
	case ConsolidationNoop:
		if len(r.Targets) != 0 || r.Proposed != nil || len(r.Relations) != 0 || r.SurvivorID != "" { return errors.New("noop must not contain mutation instructions") }
	case ConsolidationConflict:
		if len(r.Targets) == 0 { return errors.New("conflict requires at least one pinned target") }
		if r.Proposed != nil || len(r.Relations) != 0 || r.SurvivorID != "" { return errors.New("conflict must not contain mutation instructions") }
	default: return fmt.Errorf("unsupported consolidation action %q", r.Action)
	}
	return nil
}

func (r ConsolidationResult) Validate() error {
	if r.PlanID == "" { return errors.New("consolidation result plan ID is required") }
	if r.Fingerprint == "" { return errors.New("consolidation result fingerprint is required") }
	switch r.Status {
	case ConsolidationApplied:
		if r.ResultMemoryID == "" { return errors.New("applied consolidation result requires a memory ID") }
		if r.AppliedAt.IsZero() { return errors.New("applied consolidation result requires applied time") }
	case ConsolidationNoChange, ConsolidationNeedsReview:
		if r.ResultMemoryID != "" { return errors.New("non-applied consolidation result must not contain a result memory ID") }
	default: return fmt.Errorf("unsupported consolidation result status %q", r.Status)
	}
	return nil
}
