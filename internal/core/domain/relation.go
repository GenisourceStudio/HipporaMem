package domain

import (
	"errors"
	"math"
	"fmt"
	"time"
)

type RelationID string

type RelationType string

const (
	RelationSupports RelationType = "supports"
	RelationContradicts RelationType = "contradicts"
	RelationSupersedes RelationType = "supersedes"
	RelationRefines RelationType = "refines"
	RelationDuplicates RelationType = "duplicates"
	RelationDerivedFrom RelationType = "derived_from"
	RelationRelatedTo RelationType = "related_to"
	// Mnemon-style relation dimensions (one edge type per relationship view).
	RelationTemporal RelationType = "temporal"
	RelationEntity RelationType = "entity"
	RelationSemantic RelationType = "semantic"
	RelationCausal RelationType = "causal"
	RelationNarrative RelationType = "narrative"
)

type MemoryRelation struct {
	ID RelationID
	From MemoryID
	To MemoryID
	Type RelationType
	Weight float64
	Metadata map[string]string
	CreatedAt time.Time
}

type RelationDirection string

const (
	RelationDirected RelationDirection = "directed"
	RelationSymmetric RelationDirection = "symmetric"
)

type RelationTraversal string

const (
	RelationTraverseBoth RelationTraversal = "both"
	RelationTraverseForward RelationTraversal = "forward"
	RelationTraverseReverse RelationTraversal = "reverse"
	RelationTraverseNone RelationTraversal = "none"
)

// RelationTypePolicy is an immutable-by-copy semantic contract. Weight is
// relationship strength, not vector similarity. DefaultWeight is advisory.
type RelationTypePolicy struct {
	Type RelationType
	Direction RelationDirection
	Traversal RelationTraversal
	MinWeight float64
	MaxWeight float64
	DefaultWeight float64
}

var relationTypePolicyOrder = []RelationType{
	RelationSupports, RelationContradicts, RelationSupersedes, RelationRefines,
	RelationDuplicates, RelationDerivedFrom, RelationRelatedTo,
	RelationTemporal, RelationEntity, RelationSemantic, RelationCausal, RelationNarrative,
}

var relationTypePolicyTable = map[RelationType]RelationTypePolicy{
	RelationSupports: {Type:RelationSupports, Direction:RelationDirected, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.75},
	RelationContradicts: {Type:RelationContradicts, Direction:RelationSymmetric, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.90},
	RelationSupersedes: {Type:RelationSupersedes, Direction:RelationDirected, Traversal:RelationTraverseReverse, MinWeight:0, MaxWeight:1, DefaultWeight:0.95},
	RelationRefines: {Type:RelationRefines, Direction:RelationDirected, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.75},
	RelationDuplicates: {Type:RelationDuplicates, Direction:RelationSymmetric, Traversal:RelationTraverseNone, MinWeight:0, MaxWeight:1, DefaultWeight:0.95},
	RelationDerivedFrom: {Type:RelationDerivedFrom, Direction:RelationDirected, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.80},
	RelationRelatedTo: {Type:RelationRelatedTo, Direction:RelationSymmetric, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.50},
	// Mnemon-style dimensions: temporal/entity/semantic are symmetric (co-occurrence),
	// causal is directed (cause -> effect), narrative is directed (narrative flow).
	RelationTemporal: {Type:RelationTemporal, Direction:RelationSymmetric, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.20},
	RelationEntity: {Type:RelationEntity, Direction:RelationSymmetric, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.30},
	RelationSemantic: {Type:RelationSemantic, Direction:RelationSymmetric, Traversal:RelationTraverseBoth, MinWeight:0, MaxWeight:1, DefaultWeight:0.20},
	RelationCausal: {Type:RelationCausal, Direction:RelationDirected, Traversal:RelationTraverseForward, MinWeight:0, MaxWeight:1, DefaultWeight:0.70},
	RelationNarrative: {Type:RelationNarrative, Direction:RelationDirected, Traversal:RelationTraverseForward, MinWeight:0, MaxWeight:1, DefaultWeight:0.50},
}

func RelationTypePolicyFor(kind RelationType) (RelationTypePolicy, bool) {
	policy, ok := relationTypePolicyTable[kind]
	return policy, ok
}

func RelationTypePolicies() []RelationTypePolicy {
	out := make([]RelationTypePolicy, 0, len(relationTypePolicyOrder))
	for _, kind := range relationTypePolicyOrder { out = append(out, relationTypePolicyTable[kind]) }
	return out
}

func ValidateRelationWeight(kind RelationType, weight float64) error {
	policy, ok := RelationTypePolicyFor(kind)
	if !ok { return fmt.Errorf("unsupported relation type %q", kind) }
	if math.IsNaN(weight) || math.IsInf(weight, 0) || weight < policy.MinWeight || weight > policy.MaxWeight {
		return fmt.Errorf("relation %q weight must be within [%g,%g]", kind, policy.MinWeight, policy.MaxWeight)
	}
	return nil
}

func NormalizeRelationEndpoints(kind RelationType, from, to MemoryID) (MemoryID, MemoryID, error) {
	policy, ok := RelationTypePolicyFor(kind)
	if !ok { return "", "", fmt.Errorf("unsupported relation type %q", kind) }
	if from == "" || to == "" { return "", "", errors.New("relation endpoints are required") }
	if policy.Direction == RelationSymmetric && to < from { return to, from, nil }
	return from, to, nil
}

func (r MemoryRelation) Canonicalized() (MemoryRelation, error) {
	from, to, err := NormalizeRelationEndpoints(r.Type, r.From, r.To)
	if err != nil { return MemoryRelation{}, err }
	r.From, r.To = from, to
	return r, nil
}

// RelationTraversalNeighbor resolves a graph hop according to type semantics.
func RelationTraversalNeighbor(relation MemoryRelation, parentID MemoryID) (MemoryID, bool) {
	policy, ok := RelationTypePolicyFor(relation.Type)
	if !ok || !(relation.Weight > 0) { return "", false }
	switch policy.Traversal {
	case RelationTraverseBoth:
		if relation.From == parentID { return relation.To, true }
		if relation.To == parentID { return relation.From, true }
	case RelationTraverseForward:
		if relation.From == parentID { return relation.To, true }
	case RelationTraverseReverse:
		if relation.To == parentID { return relation.From, true }
	}
	return "", false
}

func (r MemoryRelation) Validate() error {
	if r.ID == "" { return errors.New("relation ID is required") }
	if r.From == "" || r.To == "" { return errors.New("relation endpoints are required") }
	if r.From == r.To { return errors.New("self relation is not allowed") }
	if err := ValidateRelationWeight(r.Type, r.Weight); err != nil { return err }
	return nil
}
