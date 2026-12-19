// Package memoryintel provides deterministic, offline-evaluable intelligence
// helpers for Core Memories. It reuses Core/extension types, never reads raw
// Session payloads, and never mutates Core-owned state.
package memoryintel

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"hippora/internal/core/domain"
)

// Canonical memory types are the union of the vocabularies declared by the two
// built-in domain policies. A type resolved here is therefore accepted by
// either policy's ValidateCandidate, and nothing outside this closed set is
// ever synthesized.
const (
	TypeProjectFact         = "project_fact"
	TypeDecision            = "decision"
	TypeConstraint          = "constraint"
	TypeTask                = "task"
	TypeProgress            = "progress"
	TypeBug                 = "bug"
	TypeLessonLearned       = "lesson_learned"
	TypeUserPreference      = "user_preference"
	TypePersonalContext     = "personal_context"
	TypeRelationshipContext = "relationship_context"
	TypeImportantEvent      = "important_event"
	TypeExperience          = "experience"
	TypeGoal                = "goal"
)

var canonicalTypes = map[string]struct{}{
	TypeProjectFact: {}, TypeDecision: {}, TypeConstraint: {}, TypeTask: {},
	TypeProgress: {}, TypeBug: {}, TypeLessonLearned: {}, TypeUserPreference: {},
	TypePersonalContext: {}, TypeRelationshipContext: {}, TypeImportantEvent: {},
	TypeExperience: {}, TypeGoal: {},
}

// legacyAliases is an explicit, closed alias table: legacy or producer-specific
// labels are mapped to one canonical type. Unknown labels are rejected rather
// than guessed, and the mapping is independent of map iteration order.
var legacyAliases = map[string]string{
	"fact":              TypeProjectFact,
	"semantic":          TypeProjectFact,
	"project":           TypeProjectFact,
	"task_item":         TypeTask,
	"progress_update":   TypeProgress,
	"constraint_record": TypeConstraint,
	"decision_record":   TypeDecision,
	"bug_report":        TypeBug,
	"lesson":            TypeLessonLearned,
	"project_goal":      TypeGoal,
	"goal_record":       TypeGoal,
	"preference":        TypeUserPreference,
	"user_fact":         TypeUserPreference,
	"user":              TypeUserPreference,
	"personal":          TypePersonalContext,
	"relationship":      TypeRelationshipContext,
	"event":             TypeImportantEvent,
	"episodic":          TypeImportantEvent,
	"conversation":      TypeImportantEvent,
	"experience_record": TypeExperience,
}

// CanonicalTypes returns the sorted canonical vocabulary.
func CanonicalTypes() []string {
	out := make([]string, 0, len(canonicalTypes))
	for t := range canonicalTypes {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// IsCanonicalType reports whether t is already a canonical type label.
func IsCanonicalType(t string) bool {
	_, ok := canonicalTypes[normalizeType(t)]
	return ok
}

func normalizeType(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	for strings.Contains(s, "__") {
		s = strings.ReplaceAll(s, "__", "_")
	}
	return strings.Trim(s, "_")
}

// ResolveType maps a raw producer label to a canonical type. It accepts exact
// canonical labels and explicit legacy aliases, normalizes case and
// case/hyphen/space separators, and rejects anything else.
func ResolveType(raw string) (string, error) {
	n := normalizeType(raw)
	if n == "" {
		return "", errors.New("memory type is empty")
	}
	if _, ok := canonicalTypes[n]; ok {
		return n, nil
	}
	if target, ok := legacyAliases[n]; ok {
		return target, nil
	}
	return "", fmt.Errorf("unknown memory type %q (allowed: %s)", raw, strings.Join(CanonicalTypes(), ", "))
}

// EvolutionRule is an explicit, reviewable permission for one type transition.
type EvolutionRule struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

func (r EvolutionRule) Validate() error {
	if _, err := ResolveType(r.From); err != nil {
		return fmt.Errorf("evolution rule from: %w", err)
	}
	if _, err := ResolveType(r.To); err != nil {
		return fmt.Errorf("evolution rule to: %w", err)
	}
	if strings.TrimSpace(r.Reason) == "" {
		return errors.New("evolution rule reason is required")
	}
	return nil
}

// DefaultEvolutionRules are the small, explicit transitions that are safe
// without a domain-policy change. Every rule is reversible only by appending
// another explicit rule; no implicit or transitive evolution is allowed.
func DefaultEvolutionRules() []EvolutionRule {
	return []EvolutionRule{
		{From: TypeProgress, To: TypeProjectFact, Reason: "completed progress becomes a durable project fact"},
		{From: TypeTask, To: TypeProgress, Reason: "a task that has started is progress"},
		{From: TypeBug, To: TypeLessonLearned, Reason: "a resolved bug is a lesson learned"},
		{From: TypeImportantEvent, To: TypeExperience, Reason: "a reflected event becomes an experience"},
		{From: TypePersonalContext, To: TypeUserPreference, Reason: "stable personal context becomes a preference"},
	}
}

// EvolveType resolves current and target through ResolveType (so aliases work
// on both sides) and permits the change only when an explicit rule matches or
// the resolved types are identical. The result does not depend on rule order.
func EvolveType(current, target string, rules []EvolutionRule) (string, error) {
	cur, err := ResolveType(current)
	if err != nil {
		return "", fmt.Errorf("current type: %w", err)
	}
	tgt, err := ResolveType(target)
	if err != nil {
		return "", fmt.Errorf("target type: %w", err)
	}
	if cur == tgt {
		return tgt, nil
	}
	for _, rule := range rules {
		if err := rule.Validate(); err != nil {
			return "", fmt.Errorf("invalid evolution rule: %w", err)
		}
		from, _ := ResolveType(rule.From)
		to, _ := ResolveType(rule.To)
		if from == cur && to == tgt {
			return tgt, nil
		}
	}
	return "", fmt.Errorf("type evolution %q -> %q is not permitted by explicit rules", cur, tgt)
}

// NormalizeCandidateType returns a copy of c whose Type is canonical. All other
// candidate fields are preserved unchanged.
func NormalizeCandidateType(c domain.MemoryCandidate) (domain.MemoryCandidate, error) {
	t, err := ResolveType(c.Type)
	if err != nil {
		return domain.MemoryCandidate{}, err
	}
	c.Type = t
	return c, nil
}
