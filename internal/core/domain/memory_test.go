package domain

import (
	"math"
	"testing"
)

func TestMemoryValidation(t *testing.T) {
	m := Memory{ID:"m1", Type:"fact", Content:"uses SQLite", Scope:Scope{Type:ScopePersonal}, Importance:0.8, Confidence:0.9, Status:MemoryActive}
	if err := m.Validate(); err != nil { t.Fatalf("valid memory rejected: %v", err) }
	m.Scope = Scope{Type:ScopeProject}
	if err := m.Validate(); err == nil { t.Fatal("project scope without ID should fail") }
	m.Scope = Scope{Type:ScopeProject, ID:"project-1"}
	m.Importance = 1.1
	if err := m.Validate(); err == nil { t.Fatal("importance above 1 should fail") }
}

func TestMemoryStatusTransitions(t *testing.T) {
	if !MemoryActive.CanTransitionTo(MemoryArchived) { t.Fatal("active memory should be archivable") }
	if !MemoryArchived.CanTransitionTo(MemoryActive) { t.Fatal("archived memory should be restorable") }
	if !MemoryArchived.CanTransitionTo(MemoryDeleted) { t.Fatal("archived memory should be deletable") }
	if MemoryDeleted.CanTransitionTo(MemoryActive) { t.Fatal("deleted memory must be terminal") }
}

func TestMemoryRejectsNonFiniteScores(t *testing.T) {
	base := Memory{ID:"m1", Type:"fact", Content:"valid", Scope:Scope{Type:ScopePersonal},
		Importance:0.5, Confidence:0.5, Status:MemoryActive}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		m := base
		m.Importance = value
		if err := m.Validate(); err == nil { t.Errorf("importance %v should be rejected", value) }
		m = base
		m.Confidence = value
		if err := m.Validate(); err == nil { t.Errorf("confidence %v should be rejected", value) }
	}
}
