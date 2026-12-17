// Package proposal implements CON-009 Update Proposal Workflow: high-risk
// Memory updates must be proposed and explicitly approved before execution.
// It classifies risk from the immutable Plan decision and enforces that a
// proposal exists with matching fingerprint before authorization.
package proposal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	consolidation "hippora/internal/consolidation/domain"
	consolidationports "hippora/internal/consolidation/ports"
)

// RiskLevel is the classified risk of a proposed update.
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// Classify determines the risk of a consolidation decision deterministically.
// Merge and delete-style operations touch multiple or existing facts => high;
// relate/refine => medium; create/noop => low (subject to confidence).
func Classify(decision consolidation.Decision) RiskLevel {
	switch decision.Action {
	case consolidation.ActionMerge, consolidation.ActionConflict:
		return RiskHigh
	case consolidation.ActionUpdate, consolidation.ActionRelate:
		return RiskMedium
	case consolidation.ActionCreate, consolidation.ActionNoop:
		if len(decision.Relations) > 0 {
			return RiskMedium
		}
		return RiskLow
	default:
		return RiskHigh // unknown action is treated as high risk (fail closed)
	}
}

// Proposal is a reviewable, immutable-by-fingerprint request to execute a Plan.
type Proposal struct {
	ID          string     `json:"id"`
	PlanID      string     `json:"plan_id"`
	Fingerprint string     `json:"fingerprint"`
	Risk        RiskLevel  `json:"risk"`
	Rationale   string     `json:"rationale"`
	CreatedAt   time.Time  `json:"created_at"`
	ApprovedAt  *time.Time `json:"approved_at,omitempty"`
	ApprovedBy  string     `json:"approved_by,omitempty"`
	RejectedAt  *time.Time `json:"rejected_at,omitempty"`
	Reason      string     `json:"reason,omitempty"`
}

func (p Proposal) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("proposal id is required")
	}
	if strings.TrimSpace(p.PlanID) == "" {
		return errors.New("plan id is required")
	}
	if strings.TrimSpace(p.Fingerprint) == "" {
		return errors.New("fingerprint is required")
	}
	switch p.Risk {
	case RiskLow, RiskMedium, RiskHigh:
	default:
		return fmt.Errorf("invalid risk %q", p.Risk)
	}
	if p.CreatedAt.IsZero() {
		return errors.New("proposal created_at is required")
	}
	return nil
}

// Store holds proposals; one proposal per Plan fingerprint.
type Store struct {
	mu     sync.RWMutex
	byPlan map[string]Proposal
}

func NewStore() *Store { return &Store{byPlan: map[string]Proposal{}} }

func (s *Store) Create(ctx context.Context, p Proposal) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.byPlan[p.PlanID]; ok {
		if existing.Fingerprint == p.Fingerprint {
			return nil
		}
		return fmt.Errorf("proposal for plan %q has a different fingerprint", p.PlanID)
	}
	s.byPlan[p.PlanID] = p
	return nil
}

func (s *Store) Approve(ctx context.Context, planID, actor string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byPlan[planID]
	if !ok {
		return fmt.Errorf("no proposal for plan %q", planID)
	}
	if p.ApprovedAt != nil || p.RejectedAt != nil {
		return errors.New("proposal already resolved")
	}
	p.ApprovedAt = &at
	p.ApprovedBy = actor
	s.byPlan[planID] = p
	return nil
}

func (s *Store) Reject(ctx context.Context, planID, reason string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.byPlan[planID]
	if !ok {
		return fmt.Errorf("no proposal for plan %q", planID)
	}
	if p.ApprovedAt != nil || p.RejectedAt != nil {
		return errors.New("proposal already resolved")
	}
	p.RejectedAt = &at
	p.Reason = reason
	s.byPlan[planID] = p
	return nil
}

func (s *Store) Get(ctx context.Context, planID string) (Proposal, bool, error) {
	if err := ctx.Err(); err != nil {
		return Proposal{}, false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.byPlan[planID]
	return p, ok, nil
}

// Gate is a consolidationports.ExecutionPolicy that requires a matching,
// approved proposal for medium/high risk plans. Low-risk plans follow the
// normal prepared/approval policy already applied by PlanRepository.
type Gate struct {
	proposals *Store
	base      consolidationports.ExecutionPolicy
}

func NewGate(proposals *Store, base consolidationports.ExecutionPolicy) (*Gate, error) {
	if proposals == nil {
		return nil, errors.New("proposal store is required")
	}
	if base == nil {
		return nil, errors.New("base execution policy is required")
	}
	return &Gate{proposals: proposals, base: base}, nil
}

func (g *Gate) AuthorizeExecution(ctx context.Context, record consolidation.PlanRecord) error {
	fingerprint, err := record.Plan.Fingerprint()
	if err != nil {
		return err
	}
	risk := Classify(record.Plan.Decision)
	if risk == RiskLow {
		return g.base.AuthorizeExecution(ctx, record)
	}
	if record.Status == consolidation.PlanApplied {
		return g.base.AuthorizeExecution(ctx, record)
	} // replay/derived repair
	p, ok, err := g.proposals.Get(ctx, record.Plan.ID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s risk update requires an explicit proposal", risk)
	}
	if p.Fingerprint != fingerprint {
		return errors.New("proposal fingerprint does not match plan")
	}
	if p.ApprovedAt == nil {
		return errors.New("proposal is not approved")
	}
	if p.RejectedAt != nil {
		return errors.New("proposal was rejected")
	}
	return g.base.AuthorizeExecution(ctx, record)
}

var _ consolidationports.ExecutionPolicy = (*Gate)(nil)
