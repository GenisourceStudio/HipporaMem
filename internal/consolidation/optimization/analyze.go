// Package optimization implements CON-007 Memory Network Optimization. It
// analyses the relation graph for duplicate and redundant relations and turns
// findings into reviewable, rollbackable proposals. The package never mutates
// canonical state: applying a proposal is a separate, explicitly authorised
// operation outside this package.
package optimization

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"hippora/internal/consolidation/proposal"
	core "hippora/internal/core/domain"
)

// FindingKind identifies why a relation was flagged.
type FindingKind string

const (
	KindExactDuplicate     FindingKind = "exact_duplicate"
	KindSymmetricDuplicate FindingKind = "symmetric_duplicate"
	KindWeakRedundant      FindingKind = "weak_redundant"
)

// Finding is one deterministic optimization opportunity. Keep is the single
// relation that should survive; Remove lists every relation that can be
// dropped without losing the relationship.
type Finding struct {
	ID     string                `json:"id"`
	Kind   FindingKind           `json:"kind"`
	Reason string                `json:"reason"`
	Keep   *core.MemoryRelation  `json:"keep,omitempty"`
	Remove []core.MemoryRelation `json:"remove"`
	Risk   proposal.RiskLevel    `json:"risk"`
}

// SkippedRelation records an input relation that could not be analysed.
type SkippedRelation struct {
	Relation core.MemoryRelation `json:"relation"`
	Reason   string              `json:"reason"`
}

// Analysis is the complete, deterministic result of analysing a graph.
type Analysis struct {
	Findings []Finding         `json:"findings"`
	Skipped  []SkippedRelation `json:"skipped"`
}

// Analyze detects exact duplicates, symmetric reversal duplicates and weak
// relations that are redundant next to a strong relation on the same pair.
// Input order does not affect the result.
func Analyze(relations []core.MemoryRelation) Analysis {
	analysis := Analysis{Findings: []Finding{}, Skipped: []SkippedRelation{}}
	type analysed struct {
		original  core.MemoryRelation
		canonical core.MemoryRelation
	}
	valid := make([]analysed, 0, len(relations))
	originals := map[core.RelationID]core.MemoryRelation{}
	for _, relation := range relations {
		if err := relation.Validate(); err != nil {
			analysis.Skipped = append(analysis.Skipped, SkippedRelation{Relation: relation, Reason: err.Error()})
			continue
		}
		canonical, err := relation.Canonicalized()
		if err != nil {
			analysis.Skipped = append(analysis.Skipped, SkippedRelation{Relation: relation, Reason: err.Error()})
			continue
		}
		valid = append(valid, analysed{original: relation, canonical: canonical})
		originals[relation.ID] = relation
	}
	sort.Slice(valid, func(i, j int) bool {
		if valid[i].canonical.ID != valid[j].canonical.ID {
			return valid[i].canonical.ID < valid[j].canonical.ID
		}
		return string(valid[i].canonical.Type) < string(valid[j].canonical.Type)
	})
	sort.Slice(analysis.Skipped, func(i, j int) bool { return analysis.Skipped[i].Reason < analysis.Skipped[j].Reason })

	removedIDs := map[core.RelationID]bool{}
	keeperIDs := map[core.RelationID]bool{}

	// Exact and symmetric duplicate groups share a canonical key.
	groups := map[string][]core.MemoryRelation{}
	for _, relation := range valid {
		key := string(relation.canonical.From) + "\x00" + string(relation.canonical.To) + "\x00" + string(relation.canonical.Type)
		groups[key] = append(groups[key], relation.canonical)
	}
	groupKeys := make([]string, 0, len(groups))
	for key := range groups {
		groupKeys = append(groupKeys, key)
	}
	sort.Strings(groupKeys)
	for _, key := range groupKeys {
		group := groups[key]
		if len(group) < 2 {
			continue
		}
		keep := group[0]
		remove := append([]core.MemoryRelation(nil), group[1:]...)
		kind := KindExactDuplicate
		for _, relation := range remove {
			original := originals[relation.ID]
			originalKeep := originals[keep.ID]
			if original.From != originalKeep.From || original.To != originalKeep.To {
				kind = KindSymmetricDuplicate
				break
			}
		}
		analysis.Findings = append(analysis.Findings, newFinding(kind, keep, remove,
			fmt.Sprintf("%d relations share endpoints %s->%s and type %s", len(group), keep.From, keep.To, keep.Type)))
		keeperIDs[keep.ID] = true
		for _, relation := range remove {
			removedIDs[relation.ID] = true
		}
	}

	// A weak generic relation is redundant beside a strong specific relation
	// on the same unordered pair.
	byPair := map[string][]core.MemoryRelation{}
	for _, relation := range valid {
		key := pairKey(relation.canonical.From, relation.canonical.To)
		byPair[key] = append(byPair[key], relation.canonical)
	}
	pairKeys := make([]string, 0, len(byPair))
	for key := range byPair {
		pairKeys = append(pairKeys, key)
	}
	sort.Strings(pairKeys)
	for _, key := range pairKeys {
		group := byPair[key]
		hasStrong := false
		keeper := group[0]
		for _, relation := range group {
			if isStrong(relation) {
				hasStrong = true
				keeper = relation
				break
			}
		}
		if !hasStrong {
			continue
		}
		weak := weakRedundant(group, removedIDs, keeperIDs)
		if weak == nil {
			continue
		}
		analysis.Findings = append(analysis.Findings, newFinding(KindWeakRedundant, *weak, []core.MemoryRelation{*weak},
			fmt.Sprintf("weak %s (weight %.2f) is redundant beside strong %s (weight %.2f) on the same pair",
				weak.Type, weak.Weight, keeper.Type, keeper.Weight)))
		removedIDs[weak.ID] = true
	}

	sort.Slice(analysis.Findings, func(i, j int) bool { return analysis.Findings[i].ID < analysis.Findings[j].ID })
	return analysis
}

func newFinding(kind FindingKind, keep core.MemoryRelation, remove []core.MemoryRelation, reason string) Finding {
	copied := append([]core.MemoryRelation(nil), remove...)
	sort.Slice(copied, func(i, j int) bool { return copied[i].ID < copied[j].ID })
	payload := struct {
		Kind   FindingKind
		Keep   core.RelationID
		Remove []core.RelationID
	}{Kind: kind, Keep: keep.ID, Remove: make([]core.RelationID, 0, len(copied))}
	for _, relation := range copied {
		payload.Remove = append(payload.Remove, relation.ID)
	}
	id := digest("finding", payload)
	risk := classifyRisk(kind, append([]core.MemoryRelation{keep}, copied...))
	return Finding{ID: id, Kind: kind, Reason: reason, Keep: &keep, Remove: copied, Risk: risk}
}

func classifyRisk(kind FindingKind, involved []core.MemoryRelation) proposal.RiskLevel {
	risk := proposal.RiskLow
	if kind == KindWeakRedundant {
		risk = proposal.RiskMedium
	}
	for _, relation := range involved {
		if relation.Type == core.RelationContradicts || relation.Type == core.RelationSupersedes {
			risk = proposal.RiskHigh
			break
		}
	}
	return risk
}

func isStrong(relation core.MemoryRelation) bool {
	if relation.Weight < 0.8 {
		return false
	}
	switch relation.Type {
	case core.RelationSupports, core.RelationRefines, core.RelationDuplicates, core.RelationSupersedes:
		return true
	default:
		return false
	}
}

func weakRedundant(group []core.MemoryRelation, removedIDs, keeperIDs map[core.RelationID]bool) *core.MemoryRelation {
	var best *core.MemoryRelation
	for i := range group {
		candidate := group[i]
		// Weak auto edges: the legacy related_to plus the Mnemon-style weak
		// dimensions (temporal / entity / semantic). Strong semantic relations
		// (supports / contradicts / supersedes / refines / duplicates) are never
		// treated as redundant weak edges here.
		switch candidate.Type {
		case core.RelationRelatedTo, core.RelationTemporal, core.RelationEntity, core.RelationSemantic:
		default:
			continue
		}
		if candidate.Weight > 0.6 {
			continue
		}
		if removedIDs[candidate.ID] || keeperIDs[candidate.ID] {
			continue
		}
		if best == nil || candidate.Weight < best.Weight || (candidate.Weight == best.Weight && candidate.ID < best.ID) {
			copied := candidate
			best = &copied
		}
	}
	return best
}

func pairKey(a, b core.MemoryID) string {
	if a < b {
		return string(a) + "\x00" + string(b)
	}
	return string(b) + "\x00" + string(a)
}

func digest(prefix string, payload any) string {
	encoded, err := marshalCanonical(payload)
	if err != nil {
		return prefix + "-error"
	}
	sum := sha256.Sum256(append([]byte(prefix+":"), encoded...))
	return prefix + "-" + hex.EncodeToString(sum[:16])
}

// Metrics are the evaluable graph statistics before and after a proposal.
type Metrics struct {
	Total               int `json:"total"`
	UniquePairs         int `json:"unique_pairs"`
	ExactDuplicates     int `json:"exact_duplicates"`
	SymmetricDuplicates int `json:"symmetric_duplicates"`
	WeakRedundant       int `json:"weak_redundant"`
	Invalid             int `json:"invalid"`
}

// Evaluate computes graph statistics from an analysis of the supplied graph.
func Evaluate(relations []core.MemoryRelation) Metrics {
	analysis := Analyze(relations)
	metrics := Metrics{Total: len(relations), Invalid: len(analysis.Skipped)}
	pairs := map[string]struct{}{}
	for _, relation := range relations {
		if err := relation.Validate(); err != nil {
			continue
		}
		canonical, err := relation.Canonicalized()
		if err != nil {
			continue
		}
		pairs[pairKey(canonical.From, canonical.To)] = struct{}{}
	}
	metrics.UniquePairs = len(pairs)
	for _, finding := range analysis.Findings {
		switch finding.Kind {
		case KindExactDuplicate:
			metrics.ExactDuplicates++
		case KindSymmetricDuplicate:
			metrics.SymmetricDuplicates++
		case KindWeakRedundant:
			metrics.WeakRedundant++
		}
	}
	return metrics
}

// Improvement compares two evaluations.
type Improvement struct {
	RelationsRemoved    int `json:"relations_removed"`
	DuplicateReduction  int `json:"duplicate_reduction"`
	RedundancyReduction int `json:"redundancy_reduction"`
}

func Compare(before, after Metrics) Improvement {
	return Improvement{
		RelationsRemoved:    before.Total - after.Total,
		DuplicateReduction:  (before.ExactDuplicates + before.SymmetricDuplicates) - (after.ExactDuplicates + after.SymmetricDuplicates),
		RedundancyReduction: before.WeakRedundant - after.WeakRedundant,
	}
}

// Simulate returns a copy of the graph with the proposal's relations removed
// (or restored). It performs no I/O and never mutates its input.
func Simulate(relations []core.MemoryRelation, p Proposal) []core.MemoryRelation {
	affected := map[core.RelationID]bool{}
	for _, relation := range p.Relations {
		affected[relation.ID] = true
	}
	if p.Action == ActionRestore {
		out := append([]core.MemoryRelation(nil), relations...)
		for _, relation := range p.Relations {
			if _, exists := affected[relation.ID]; exists {
				out = append(out, relation)
			}
		}
		return dedupeRelations(out)
	}
	out := make([]core.MemoryRelation, 0, len(relations))
	for _, relation := range relations {
		if !affected[relation.ID] {
			out = append(out, relation)
		}
	}
	return out
}

func dedupeRelations(relations []core.MemoryRelation) []core.MemoryRelation {
	seen := map[core.RelationID]bool{}
	out := make([]core.MemoryRelation, 0, len(relations))
	for _, relation := range relations {
		if seen[relation.ID] {
			continue
		}
		seen[relation.ID] = true
		out = append(out, relation)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
