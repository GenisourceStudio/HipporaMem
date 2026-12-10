package domain

import (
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
