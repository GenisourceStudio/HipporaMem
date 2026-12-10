package domain

import "testing"

func TestMemoryRelationValidation(t *testing.T) {
	r := MemoryRelation{ID:"r1", From:"m1", To:"m2", Type:RelationSupports, Weight:0.7}
	if err := r.Validate(); err != nil { t.Fatalf("valid relation rejected: %v", err) }
	r.To = r.From
	if err := r.Validate(); err == nil { t.Fatal("self relation should fail") }
}
