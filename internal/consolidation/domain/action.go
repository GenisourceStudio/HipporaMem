package domain

import (
	"errors"
	"fmt"
	"math"
	"time"

	core "hippora/internal/core/domain"
)

// Action is the adjudicated disposition for one extracted memory candidate.
type Action string

const (
	ActionCreate   Action = "create"
	ActionUpdate   Action = "update"
	ActionMerge    Action = "merge"
	ActionRelate   Action = "relate"
	ActionNoop     Action = "noop"
	ActionConflict Action = "conflict"
)

// TargetSnapshot pins a decision to the exact memory revision inspected by the
// adjudicator. Execution must reject the plan if the target has since changed.
type TargetSnapshot struct {
	MemoryID  core.MemoryID
	Scope     core.Scope
	UpdatedAt time.Time
}

// RelationProposal describes a relation to an existing target. The target
// must also appear in Decision.Targets so its scope and revision are pinned.
type RelationProposal struct {
	TargetID core.MemoryID
	Type     core.RelationType
	Weight   float64
}

// Decision is a model/provider-neutral adjudication result. It contains no
// persistence instructions and must be validated before a planner creates a
// durable execution plan.
type Decision struct {
	Action      Action
	Targets     []TargetSnapshot
	Proposed    *core.MemoryCandidate
	Relations   []RelationProposal
	Confidence  float64
	Rationale   string
}

func (d Decision) Validate(scope core.Scope) error {
	if err := scope.Validate(); err != nil {
		return fmt.Errorf("invalid decision scope: %w", err)
	}
	if math.IsNaN(d.Confidence) || math.IsInf(d.Confidence, 0) || d.Confidence < 0 || d.Confidence > 1 {
		return errors.New("decision confidence must be within [0,1]")
	}

	targets := make(map[core.MemoryID]TargetSnapshot, len(d.Targets))
	for _, target := range d.Targets {
		if target.MemoryID == "" {
			return errors.New("target memory ID is required")
		}
		if err := target.Scope.Validate(); err != nil {
			return fmt.Errorf("invalid target scope: %w", err)
		}
		if target.Scope != scope {
			return errors.New("consolidation targets must belong to the candidate scope")
		}
		if target.UpdatedAt.IsZero() {
			return errors.New("target revision timestamp is required")
		}
		if _, exists := targets[target.MemoryID]; exists {
			return fmt.Errorf("duplicate target memory ID %q", target.MemoryID)
		}
		targets[target.MemoryID] = target
	}

	if d.Proposed != nil {
		if err := d.Proposed.Validate(); err != nil {
			return fmt.Errorf("invalid proposed memory: %w", err)
		}
	}
	for _, relation := range d.Relations {
		if _, exists := targets[relation.TargetID]; !exists {
			return fmt.Errorf("relation target %q is not revision-pinned", relation.TargetID)
		}
		if relation.TargetID == "" {
			return errors.New("relation target ID is required")
		}
		switch relation.Type {
		case core.RelationSupports, core.RelationContradicts, core.RelationSupersedes,
			core.RelationRefines, core.RelationDuplicates, core.RelationDerivedFrom,
			core.RelationRelatedTo:
		default:
			return fmt.Errorf("unsupported relation type %q", relation.Type)
		}
		if math.IsNaN(relation.Weight) || math.IsInf(relation.Weight, 0) || relation.Weight < 0 || relation.Weight > 1 {
			return errors.New("relation weight must be within [0,1]")
		}
	}

	switch d.Action {
	case ActionCreate:
		if len(d.Targets) != 0 || d.Proposed != nil || len(d.Relations) != 0 {
			return errors.New("create decision must not contain targets, proposed memory, or relations")
		}
	case ActionUpdate:
		if len(d.Targets) != 1 || d.Proposed == nil || len(d.Relations) != 0 {
			return errors.New("update decision requires exactly one target and a proposed memory")
		}
	case ActionMerge:
		if len(d.Targets) < 2 || d.Proposed == nil || len(d.Relations) != 0 {
			return errors.New("merge decision requires at least two targets and a proposed memory")
		}
	case ActionRelate:
		if len(d.Targets) == 0 || len(d.Relations) == 0 || d.Proposed != nil {
			return errors.New("relate decision requires targets and relations, but no proposed memory")
		}
	case ActionNoop:
		if len(d.Targets) != 0 || d.Proposed != nil || len(d.Relations) != 0 {
			return errors.New("noop decision must not contain mutation targets or proposals")
		}
	case ActionConflict:
		if len(d.Targets) == 0 || d.Proposed != nil || len(d.Relations) != 0 {
			return errors.New("conflict decision requires at least one target and must not propose mutations")
		}
	default:
		return fmt.Errorf("unsupported consolidation action %q", d.Action)
	}
	return nil
}

// Plan is an immutable proposal envelope. Stage 5.1 defines and validates this
// contract only; execution and transactional application are later stages.
type Plan struct {
	ID        string
	Scope     core.Scope
	Candidate core.MemoryCandidate
	Decision  Decision
	CreatedAt time.Time
}

func (p Plan) Validate() error {
	if p.ID == "" {
		return errors.New("consolidation plan ID is required")
	}
	if p.CreatedAt.IsZero() {
		return errors.New("consolidation plan creation time is required")
	}
	if err := p.Scope.Validate(); err != nil {
		return fmt.Errorf("invalid plan scope: %w", err)
	}
	if err := p.Candidate.Validate(); err != nil {
		return fmt.Errorf("invalid plan candidate: %w", err)
	}
	return p.Decision.Validate(p.Scope)
}
