package domain

import (
	"math"
	"testing"
)

func TestRelationTypePolicyRegistryIsCompleteAndStable(t *testing.T) {
	expected := map[RelationType]struct {
		direction RelationDirection
		traversal RelationTraversal
		defaultWeight float64
	}{
		RelationSupports: {RelationDirected, RelationTraverseBoth, 0.75},
		RelationContradicts: {RelationSymmetric, RelationTraverseBoth, 0.90},
		RelationSupersedes: {RelationDirected, RelationTraverseReverse, 0.95},
		RelationRefines: {RelationDirected, RelationTraverseBoth, 0.75},
		RelationDuplicates: {RelationSymmetric, RelationTraverseNone, 0.95},
		RelationDerivedFrom: {RelationDirected, RelationTraverseBoth, 0.80},
		RelationRelatedTo: {RelationSymmetric, RelationTraverseBoth, 0.50},
		RelationTemporal: {RelationSymmetric, RelationTraverseBoth, 0.20},
		RelationEntity: {RelationSymmetric, RelationTraverseBoth, 0.30},
		RelationSemantic: {RelationSymmetric, RelationTraverseBoth, 0.20},
		RelationCausal: {RelationDirected, RelationTraverseForward, 0.70},
		RelationNarrative: {RelationDirected, RelationTraverseForward, 0.50},
	}
	policies := RelationTypePolicies()
	if len(policies) != len(expected) { t.Fatalf("policy count = %d, want %d", len(policies), len(expected)) }
	for _, policy := range policies {
		want, ok := expected[policy.Type]
		if !ok { t.Fatalf("unexpected policy type %q", policy.Type) }
		if policy.Direction != want.direction || policy.Traversal != want.traversal || policy.DefaultWeight != want.defaultWeight {
			t.Errorf("policy %q = %+v, want direction=%s traversal=%s default=%g", policy.Type, policy, want.direction, want.traversal, want.defaultWeight)
		}
		if policy.MinWeight != 0 || policy.MaxWeight != 1 {
			t.Errorf("policy %q weight range = [%g,%g], want [0,1]", policy.Type, policy.MinWeight, policy.MaxWeight)
		}
		got, ok := RelationTypePolicyFor(policy.Type)
		if !ok || got != policy { t.Errorf("lookup for %q = %+v, %v; want %+v, true", policy.Type, got, ok, policy) }
	}
	if _, ok := RelationTypePolicyFor("unknown"); ok { t.Fatal("unknown relation type unexpectedly has a policy") }
}

func TestRelationPolicyValidatesWeightsAndDoesNotRewriteExplicitZero(t *testing.T) {
	for _, kind := range relationTypePolicyOrder {
		for _, weight := range []float64{0, 0.5, 1} {
			if err := ValidateRelationWeight(kind, weight); err != nil { t.Errorf("%s weight %g: %v", kind, weight, err) }
		}
		for _, weight := range []float64{-0.01, 1.01, math.NaN(), math.Inf(1), math.Inf(-1)} {
			if err := ValidateRelationWeight(kind, weight); err == nil { t.Errorf("%s weight %v should be rejected", kind, weight) }
		}
	}
	if err := ValidateRelationWeight("unknown", 0.5); err == nil { t.Fatal("unknown relation type must be rejected") }
}

func TestSymmetricEndpointsAreCanonicalAndDirectedEndpointsArePreserved(t *testing.T) {
	from, to, err := NormalizeRelationEndpoints(RelationRelatedTo, "z-memory", "a-memory")
	if err != nil { t.Fatal(err) }
	if from != "a-memory" || to != "z-memory" { t.Fatalf("symmetric endpoints = %s -> %s", from, to) }
	from, to, err = NormalizeRelationEndpoints(RelationSupports, "z-memory", "a-memory")
	if err != nil { t.Fatal(err) }
	if from != "z-memory" || to != "a-memory" { t.Fatalf("directed endpoints were reversed: %s -> %s", from, to) }
}
