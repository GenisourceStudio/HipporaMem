package memoryintel

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions/evidence"
)

const (
	roleSupports    = "supports"
	roleContradicts = "contradicts"
)

// ConflictSide preserves one Memory together with all of its evidence. Both
// sides are always retained; detection never picks a winner.
type ConflictSide struct {
	Memory        domain.Memory     `json:"memory"`
	Supporting    []evidence.Record `json:"supporting"`
	Contradicting []evidence.Record `json:"contradicting"`
	Context       []evidence.Record `json:"context,omitempty"`
}

// Conflict is one reviewable semantic disagreement between two Memories.
type Conflict struct {
	ID     string       `json:"id"`
	Scope  domain.Scope `json:"scope"`
	Left   ConflictSide `json:"left"`
	Right  ConflictSide `json:"right"`
	Reason string       `json:"reason"`
}

func (c Conflict) Validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("conflict ID is required")
	}
	if err := c.Scope.Validate(); err != nil {
		return fmt.Errorf("conflict scope: %w", err)
	}
	if c.Left.Memory.ID == "" || c.Right.Memory.ID == "" {
		return errors.New("conflict requires both memory IDs")
	}
	if c.Left.Memory.ID == c.Right.Memory.ID {
		return errors.New("conflict sides must be different memories")
	}
	if strings.TrimSpace(c.Reason) == "" {
		return errors.New("conflict reason is required")
	}
	return nil
}

// DetectConflicts finds reviewable disagreements. It never mutates or drops a
// Memory: two sides are kept whenever they are about the same fact slot but
// assert different values, or when evidence from a shared source supports one
// and contradicts the other.
func DetectConflicts(memories []domain.Memory, records []evidence.Record) ([]Conflict, error) {
	byMemory := make(map[domain.MemoryID][]evidence.Record, len(memories))
	for _, r := range records {
		if err := r.Validate(); err != nil {
			return nil, fmt.Errorf("invalid evidence record %q: %w", r.ID, err)
		}
		byMemory[r.MemoryID] = append(byMemory[r.MemoryID], r)
	}
	for id := range byMemory {
		sort.Slice(byMemory[id], func(i, j int) bool { return byMemory[id][i].ID < byMemory[id][j].ID })
	}

	out := make([]Conflict, 0)
	for i := 0; i < len(memories); i++ {
		for j := i + 1; j < len(memories); j++ {
			a, b := memories[i], memories[j]
			if a.ID == b.ID || a.Scope != b.Scope {
				continue
			}
			if ta, err := ResolveType(a.Type); err == nil {
				if tb, err := ResolveType(b.Type); err == nil && ta != tb {
					continue
				}
			}
			ae, be := entitySet(a.Entities), entitySet(b.Entities)
			if len(ae) > 0 && len(be) > 0 && jaccard(ae, be) == 0 {
				continue // different subjects, not a conflict
			}

			cueA, valA := attributeValue(a.Content)
			cueB, valB := attributeValue(b.Content)
			differentValue := cueA != "" && cueA == cueB && valA != "" && valB != "" && valA != valB

			opposed, opposedReason := evidenceOpposition(a, b, byMemory[a.ID], byMemory[b.ID])
			if !differentValue && !opposed {
				continue
			}

			reason := "same_predicate_different_value"
			if opposed {
				reason = opposedReason
			}
			conflict := Conflict{
				ID:     conflictID(a.ID, b.ID),
				Scope:  a.Scope,
				Left:   sideFor(a, byMemory[a.ID]),
				Right:  sideFor(b, byMemory[b.ID]),
				Reason: reason,
			}
			if err := conflict.Validate(); err != nil {
				return nil, err
			}
			out = append(out, conflict)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func conflictID(a, b domain.MemoryID) string {
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("conflict:%s:%s", a, b)
}

func sideFor(m domain.Memory, records []evidence.Record) ConflictSide {
	side := ConflictSide{Memory: m}
	for _, r := range records {
		switch r.Role {
		case roleSupports:
			side.Supporting = append(side.Supporting, r)
		case roleContradicts:
			side.Contradicting = append(side.Contradicting, r)
		case "context":
			side.Context = append(side.Context, r)
		}
	}
	if side.Supporting == nil {
		side.Supporting = []evidence.Record{}
	}
	if side.Contradicting == nil {
		side.Contradicting = []evidence.Record{}
	}
	if side.Context == nil {
		side.Context = []evidence.Record{}
	}
	return side
}

// evidenceOpposition reports whether a shared source is used as support for
// one side and contradiction for the other. Evidence IDs are intentionally not
// required to match: the shared SourceRef is the trust boundary.
func evidenceOpposition(a, b domain.Memory, ra, rb []evidence.Record) (bool, string) {
	roleA, roleB := map[string]string{}, map[string]string{}
	for _, r := range ra {
		roleA[r.SourceRef] = r.Role
	}
	for _, r := range rb {
		roleB[r.SourceRef] = r.Role
	}
	for ref, leftRole := range roleA {
		rightRole, shared := roleB[ref]
		if !shared {
			continue
		}
		if (leftRole == roleSupports && rightRole == roleContradicts) ||
			(leftRole == roleContradicts && rightRole == roleSupports) {
			return true, "contradicting_evidence_from_shared_source"
		}
	}
	return false, ""
}

// ReviewMeta identifies the consolidation plan that carries a review request.
type ReviewMeta struct {
	PlanID         string
	Fingerprint    string
	IdempotencyKey string
}

func (m ReviewMeta) Validate() error {
	if strings.TrimSpace(m.PlanID) == "" {
		return errors.New("review plan ID is required")
	}
	if strings.TrimSpace(m.Fingerprint) == "" {
		return errors.New("review fingerprint is required")
	}
	if strings.TrimSpace(m.IdempotencyKey) == "" {
		return errors.New("review idempotency key is required")
	}
	return nil
}

// ReviewDecision is an explicit human choice. There is no implicit winner.
type ReviewDecision string

const (
	ReviewNeedsMoreEvidence ReviewDecision = "needs_more_evidence"
	ReviewKeepBoth          ReviewDecision = "keep_both"
	ReviewKeepLeft          ReviewDecision = "keep_left"
	ReviewKeepRight         ReviewDecision = "keep_right"
)

// ReviewOutcome is the audit record for a decision. A reviewer and a reason
// are mandatory so an automatic overwrite cannot masquerade as a review.
type ReviewOutcome struct {
	ConflictID string         `json:"conflict_id"`
	Decision   ReviewDecision `json:"decision"`
	Reviewer   string         `json:"reviewer"`
	Reason     string         `json:"reason"`
	DecidedAt  time.Time      `json:"decided_at"`
}

func (o ReviewOutcome) Validate() error {
	if strings.TrimSpace(o.ConflictID) == "" {
		return errors.New("review conflict ID is required")
	}
	switch o.Decision {
	case ReviewNeedsMoreEvidence, ReviewKeepBoth, ReviewKeepLeft, ReviewKeepRight:
	default:
		return fmt.Errorf("unsupported review decision %q", o.Decision)
	}
	if strings.TrimSpace(o.Reviewer) == "" {
		return errors.New("review reviewer is required")
	}
	if strings.TrimSpace(o.Reason) == "" {
		return errors.New("review reason is required")
	}
	if o.DecidedAt.IsZero() {
		return errors.New("review decision time is required")
	}
	return nil
}

// BuildConflictRequest produces a Core ConsolidationRequest with the
// conflict action: pinned targets, no proposal, merge survivor or relations.
// Core therefore routes it to needs_review rather than applying a mutation.
func BuildConflictRequest(c Conflict, meta ReviewMeta) (domain.ConsolidationRequest, error) {
	if err := c.Validate(); err != nil {
		return domain.ConsolidationRequest{}, err
	}
	if err := meta.Validate(); err != nil {
		return domain.ConsolidationRequest{}, err
	}
	leftRev, err := revisionOf(c.Left.Memory)
	if err != nil {
		return domain.ConsolidationRequest{}, fmt.Errorf("left side: %w", err)
	}
	rightRev, err := revisionOf(c.Right.Memory)
	if err != nil {
		return domain.ConsolidationRequest{}, fmt.Errorf("right side: %w", err)
	}
	req := domain.ConsolidationRequest{
		PlanID: meta.PlanID, Fingerprint: meta.Fingerprint, IdempotencyKey: meta.IdempotencyKey,
		Scope: c.Scope, Candidate: candidateFrom(c.Left.Memory),
		Action: domain.ConsolidationConflict,
		Targets: []domain.ConsolidationTarget{
			{MemoryID: c.Left.Memory.ID, Scope: c.Left.Memory.Scope, ExpectedUpdatedAt: leftRev},
			{MemoryID: c.Right.Memory.ID, Scope: c.Right.Memory.Scope, ExpectedUpdatedAt: rightRev},
		},
	}
	if err := req.Validate(); err != nil {
		return domain.ConsolidationRequest{}, fmt.Errorf("build conflict request: %w", err)
	}
	return req, nil
}

// BuildReviewRequest translates an explicit review outcome into a Core
// consolidation request. keep_both records a contradicts relation; keep_left
// and keep_right use merge with the chosen side as the surviving source-ref
// carrier. No path silently discards a side without an explicit decision.
func BuildReviewRequest(c Conflict, outcome ReviewOutcome, meta ReviewMeta) (domain.ConsolidationRequest, error) {
	if err := outcome.Validate(); err != nil {
		return domain.ConsolidationRequest{}, err
	}
	if outcome.ConflictID != c.ID {
		return domain.ConsolidationRequest{}, errors.New("review outcome refers to a different conflict")
	}
	if outcome.Decision == ReviewNeedsMoreEvidence {
		return BuildConflictRequest(c, meta)
	}
	if err := c.Validate(); err != nil {
		return domain.ConsolidationRequest{}, err
	}
	if err := meta.Validate(); err != nil {
		return domain.ConsolidationRequest{}, err
	}
	leftRev, err := revisionOf(c.Left.Memory)
	if err != nil {
		return domain.ConsolidationRequest{}, fmt.Errorf("left side: %w", err)
	}
	rightRev, err := revisionOf(c.Right.Memory)
	if err != nil {
		return domain.ConsolidationRequest{}, fmt.Errorf("right side: %w", err)
	}
	req := domain.ConsolidationRequest{
		PlanID: meta.PlanID, Fingerprint: meta.Fingerprint, IdempotencyKey: meta.IdempotencyKey,
		Scope: c.Scope, Candidate: candidateFrom(c.Left.Memory),
		Targets: []domain.ConsolidationTarget{
			{MemoryID: c.Left.Memory.ID, Scope: c.Left.Memory.Scope, ExpectedUpdatedAt: leftRev},
			{MemoryID: c.Right.Memory.ID, Scope: c.Right.Memory.Scope, ExpectedUpdatedAt: rightRev},
		},
	}
	switch outcome.Decision {
	case ReviewKeepBoth:
		req.Action = domain.ConsolidationRelate
		req.Relations = []domain.ConsolidationRelation{{
			TargetID: c.Right.Memory.ID, Type: domain.RelationContradicts,
			Weight: relationDefaultWeight(domain.RelationContradicts),
		}}
	case ReviewKeepLeft, ReviewKeepRight:
		req.Action = domain.ConsolidationMerge
		survivor := c.Left.Memory
		if outcome.Decision == ReviewKeepRight {
			survivor = c.Right.Memory
		}
		proposed := candidateFrom(survivor)
		proposed.SourceRefs = mergedSourceRefs(c.Left.Memory, c.Right.Memory)
		req.SurvivorID = survivor.ID
		req.Proposed = &proposed
	}
	if err := req.Validate(); err != nil {
		return domain.ConsolidationRequest{}, fmt.Errorf("build review request: %w", err)
	}
	return req, nil
}

func revisionOf(m domain.Memory) (time.Time, error) {
	if !m.UpdatedAt.IsZero() {
		return m.UpdatedAt, nil
	}
	if !m.CreatedAt.IsZero() {
		return m.CreatedAt, nil
	}
	return time.Time{}, errors.New("memory has no revision timestamp")
}

func candidateFrom(m domain.Memory) domain.MemoryCandidate {
	return domain.MemoryCandidate{
		Type: m.Type, Content: m.Content, Confidence: m.Confidence, Importance: m.Importance,
		Tags: m.Tags, Entities: m.Entities, Metadata: m.Metadata, SourceRefs: m.CanonicalSourceRefs(),
	}
}

// mergedSourceRefs carries both sides' provenance into an explicit merge so a
// reviewed overwrite still traces the losing side's sources.
func mergedSourceRefs(a, b domain.Memory) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, ref := range append(append([]string{}, a.CanonicalSourceRefs()...), b.CanonicalSourceRefs()...) {
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

func relationDefaultWeight(kind domain.RelationType) float64 {
	if policy, ok := domain.RelationTypePolicyFor(kind); ok {
		return policy.DefaultWeight
	}
	return 0.9
}
