package optimization

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hippora/internal/consolidation/proposal"
	core "hippora/internal/core/domain"
)

// Action describes the direction of an optimization proposal. Rollback is
// represented as its own reviewable proposal, never as a direct mutation.
type Action string

const (
	ActionRemove  Action = "remove"
	ActionRestore Action = "restore"
)

// Proposal is a reviewable change to the relation graph. Relations is the
// exact set of original relation records involved; for ActionRemove they are
// deleted, for ActionRestore they are recreated. Keeping the full records is
// what makes the proposal rollbackable.
type Proposal struct {
	ID          string                `json:"id"`
	BatchID     string                `json:"batch_id"`
	Action      Action                `json:"action"`
	Relations   []core.MemoryRelation `json:"relations"`
	Reason      string                `json:"reason"`
	Risk        proposal.RiskLevel    `json:"risk"`
	Fingerprint string                `json:"fingerprint"`
	CreatedAt   time.Time             `json:"created_at"`
}

func (p Proposal) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("optimization proposal id is required")
	}
	if strings.TrimSpace(p.BatchID) == "" {
		return errors.New("optimization proposal batch id is required")
	}
	if p.Action != ActionRemove && p.Action != ActionRestore {
		return fmt.Errorf("unsupported optimization action %q", p.Action)
	}
	if len(p.Relations) == 0 {
		return errors.New("optimization proposal has no relations")
	}
	seen := map[core.RelationID]bool{}
	for _, relation := range p.Relations {
		if err := relation.Validate(); err != nil {
			return fmt.Errorf("invalid proposed relation: %w", err)
		}
		if seen[relation.ID] {
			return fmt.Errorf("duplicate proposed relation %q", relation.ID)
		}
		seen[relation.ID] = true
	}
	if strings.TrimSpace(p.Reason) == "" {
		return errors.New("optimization proposal reason is required")
	}
	switch p.Risk {
	case proposal.RiskLow, proposal.RiskMedium, proposal.RiskHigh:
	default:
		return fmt.Errorf("invalid optimization risk %q", p.Risk)
	}
	if p.CreatedAt.IsZero() {
		return errors.New("optimization proposal timestamp is required")
	}
	fingerprint, err := p.ComputeFingerprint()
	if err != nil {
		return err
	}
	if fingerprint != p.Fingerprint {
		return errors.New("optimization proposal fingerprint does not match its relations")
	}
	return nil
}

// ComputeFingerprint digests the action and the exact relation set, with
// relation ordering normalised.
func (p Proposal) ComputeFingerprint() (string, error) {
	relations := append([]core.MemoryRelation(nil), p.Relations...)
	sort.Slice(relations, func(i, j int) bool { return relations[i].ID < relations[j].ID })
	encoded, err := marshalCanonical(struct {
		Action    Action
		Relations []core.MemoryRelation
	}{Action: p.Action, Relations: relations})
	if err != nil {
		return "", fmt.Errorf("encode optimization proposal fingerprint: %w", err)
	}
	sum := sha256Sum(encoded)
	return hexEncode(sum), nil
}

// Batch is one planned optimization with its review record and before/after
// evaluation. It is inert data: nothing is applied by constructing a Batch.
type Batch struct {
	ID          string      `json:"id"`
	Findings    []Finding   `json:"findings"`
	Proposal    Proposal    `json:"proposal"`
	Before      Metrics     `json:"before"`
	After       Metrics     `json:"after"`
	Improvement Improvement `json:"improvement"`
	CreatedAt   time.Time   `json:"created_at"`
}

func (b Batch) Validate() error {
	if strings.TrimSpace(b.ID) == "" {
		return errors.New("optimization batch id is required")
	}
	if len(b.Findings) == 0 {
		return errors.New("optimization batch has no findings")
	}
	if b.CreatedAt.IsZero() {
		return errors.New("optimization batch timestamp is required")
	}
	if err := b.Proposal.Validate(); err != nil {
		return fmt.Errorf("validate batch proposal: %w", err)
	}
	if b.Proposal.BatchID != b.ID || b.Proposal.Action != ActionRemove {
		return errors.New("batch proposal must be a removal proposal for this batch")
	}
	expectedAfter := b.Before.Total - len(b.Proposal.Relations)
	if b.After.Total != expectedAfter {
		return fmt.Errorf("after metrics total %d does not match %d - %d", b.After.Total, b.Before.Total, len(b.Proposal.Relations))
	}
	expectedImprovement := Compare(b.Before, b.After)
	if b.Improvement != expectedImprovement {
		return fmt.Errorf("improvement %+v does not match metrics %+v", b.Improvement, expectedImprovement)
	}
	return nil
}

// Planner turns an analysis into an evaluable, reviewable Batch.
type Planner struct {
	now func() time.Time
}

func NewPlanner(now func() time.Time) *Planner {
	if now == nil {
		now = time.Now
	}
	return &Planner{now: now}
}

func (p *Planner) Plan(relations []core.MemoryRelation) (Batch, error) {
	analysis := Analyze(relations)
	if len(analysis.Findings) == 0 {
		return Batch{}, errors.New("no memory network optimization opportunities found")
	}
	findingIDs := make([]string, 0, len(analysis.Findings))
	affected := make([]core.MemoryRelation, 0)
	seen := map[core.RelationID]bool{}
	maxRisk := proposal.RiskLow
	for _, finding := range analysis.Findings {
		findingIDs = append(findingIDs, finding.ID)
		if riskRank(finding.Risk) > riskRank(maxRisk) {
			maxRisk = finding.Risk
		}
		for _, relation := range finding.Remove {
			if seen[relation.ID] {
				continue
			}
			seen[relation.ID] = true
			affected = append(affected, relation)
		}
	}
	sort.Strings(findingIDs)
	sort.Slice(affected, func(i, j int) bool { return affected[i].ID < affected[j].ID })
	now := p.now().UTC()
	batchID := digest("batch", findingIDs)
	relationIDs := make([]core.RelationID, 0, len(affected))
	for _, relation := range affected {
		relationIDs = append(relationIDs, relation.ID)
	}
	proposalID := digest("prop", struct {
		BatchID     string
		RelationIDs []core.RelationID
	}{BatchID: batchID, RelationIDs: relationIDs})
	change := Proposal{
		ID:        proposalID,
		BatchID:   batchID,
		Action:    ActionRemove,
		Relations: affected,
		Reason:    fmt.Sprintf("remove %d redundant/duplicate relation(s) from %d findings", len(affected), len(findingIDs)),
		Risk:      maxRisk,
		CreatedAt: now,
	}
	fingerprint, err := change.ComputeFingerprint()
	if err != nil {
		return Batch{}, err
	}
	change.Fingerprint = fingerprint
	if err := change.Validate(); err != nil {
		return Batch{}, fmt.Errorf("validate optimization proposal: %w", err)
	}
	before := Evaluate(relations)
	after := Evaluate(Simulate(relations, change))
	batch := Batch{
		ID:          batchID,
		Findings:    analysis.Findings,
		Proposal:    change,
		Before:      before,
		After:       after,
		Improvement: Compare(before, after),
		CreatedAt:   now,
	}
	if err := batch.Validate(); err != nil {
		return Batch{}, fmt.Errorf("validate optimization batch: %w", err)
	}
	return batch, nil
}

// RollbackProposal builds the inverse proposal for an approved batch. It keeps
// the exact original relation records so the change can be reversed without
// guessing endpoints or weights. Like the forward proposal, it must still be
// reviewed and approved before anything is applied.
func RollbackProposal(batch Batch, now time.Time) (Proposal, error) {
	if err := batch.Validate(); err != nil {
		return Proposal{}, err
	}
	if now.IsZero() {
		return Proposal{}, errors.New("rollback proposal timestamp is required")
	}
	relations := append([]core.MemoryRelation(nil), batch.Proposal.Relations...)
	ids := make([]core.RelationID, 0, len(relations))
	for _, relation := range relations {
		ids = append(ids, relation.ID)
	}
	rollback := Proposal{
		ID: digest("rollback", struct {
			BatchID     string
			RelationIDs []core.RelationID
		}{BatchID: batch.ID, RelationIDs: ids}),
		BatchID:   batch.ID,
		Action:    ActionRestore,
		Relations: relations,
		Reason:    fmt.Sprintf("rollback optimization batch %s", batch.ID),
		Risk:      batch.Proposal.Risk,
		CreatedAt: now.UTC(),
	}
	fingerprint, err := rollback.ComputeFingerprint()
	if err != nil {
		return Proposal{}, err
	}
	rollback.Fingerprint = fingerprint
	if err := rollback.Validate(); err != nil {
		return Proposal{}, fmt.Errorf("validate rollback proposal: %w", err)
	}
	return rollback, nil
}

func riskRank(risk proposal.RiskLevel) int {
	switch risk {
	case proposal.RiskLow:
		return 1
	case proposal.RiskMedium:
		return 2
	case proposal.RiskHigh:
		return 3
	default:
		return 0
	}
}

// ReviewStore reuses the consolidation proposal workflow (immutable by
// fingerprint, explicit approve/reject, one resolution per plan) for
// optimization batches. Approving here only records a decision; applying the
// change remains a separate operation outside this package.
type ReviewStore struct {
	proposals *proposal.Store
}

func NewReviewStore() *ReviewStore {
	return &ReviewStore{proposals: proposal.NewStore()}
}

func (s *ReviewStore) Submit(ctx context.Context, batch Batch) error {
	if err := batch.Validate(); err != nil {
		return err
	}
	return s.proposals.Create(ctx, s.toWorkflow(batch.ID, batch.Proposal))
}

func (s *ReviewStore) SubmitRollback(ctx context.Context, batch Batch, rollback Proposal) error {
	if err := batch.Validate(); err != nil {
		return err
	}
	if err := rollback.Validate(); err != nil {
		return err
	}
	if rollback.BatchID != batch.ID || rollback.Action != ActionRestore {
		return errors.New("rollback proposal does not belong to this batch")
	}
	return s.proposals.Create(ctx, s.toWorkflow(batch.ID+":rollback", rollback))
}

func (s *ReviewStore) toWorkflow(planID string, p Proposal) proposal.Proposal {
	return proposal.Proposal{
		ID:          p.ID,
		PlanID:      planID,
		Fingerprint: p.Fingerprint,
		Risk:        p.Risk,
		Rationale:   p.Reason,
		CreatedAt:   p.CreatedAt,
	}
}

func (s *ReviewStore) Approve(ctx context.Context, batchID, actor string, now time.Time) error {
	return s.proposals.Approve(ctx, batchID, actor, now)
}

func (s *ReviewStore) ApproveRollback(ctx context.Context, batchID, actor string, now time.Time) error {
	return s.proposals.Approve(ctx, batchID+":rollback", actor, now)
}

func (s *ReviewStore) Reject(ctx context.Context, batchID, reason string, now time.Time) error {
	return s.proposals.Reject(ctx, batchID, reason, now)
}

func (s *ReviewStore) Get(ctx context.Context, batchID string) (proposal.Proposal, bool, error) {
	return s.proposals.Get(ctx, batchID)
}

func marshalCanonical(value any) ([]byte, error) { return json.Marshal(value) }

func sha256Sum(value []byte) []byte {
	sum := sha256.Sum256(value)
	return sum[:]
}

func hexEncode(value []byte) string { return hex.EncodeToString(value) }
