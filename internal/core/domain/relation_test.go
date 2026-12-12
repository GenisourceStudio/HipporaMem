package domain

import ("testing"; "math")

func TestMemoryRelationValidation(t *testing.T) {
	r := MemoryRelation{ID:"r1", From:"m1", To:"m2", Type:RelationSupports, Weight:0.7}
	if err := r.Validate(); err != nil { t.Fatalf("valid relation rejected: %v", err) }
	r.To = r.From
	if err := r.Validate(); err == nil { t.Fatal("self relation should fail") }
}

func TestMemoryRelationRejectsNonFiniteWeights(t *testing.T) {
	base := MemoryRelation{ID:"r1", From:"m1", To:"m2", Type:RelationRelatedTo, Weight:0.5}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		relation := base
		relation.Weight = value
		if err := relation.Validate(); err == nil { t.Errorf("weight %v should be rejected", value) }
	}
}
