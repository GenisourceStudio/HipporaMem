package abstraction

import (
	"strings"
	"testing"

	core "hippora/internal/core/domain"
)

func ev(id string, mem core.MemoryID, scope string) Evidence {
	return Evidence{ID: id, MemoryID: mem, SourceRef: "agent://s#" + id, Claim: "claim " + id, ScopeID: scope}
}

func TestDeriveRequiresIndependentEvidenceAndPreservesChain(t *testing.T) {
	evidence := []Evidence{ev("e2", "m2", "p"), ev("e1", "m1", "p")}
	a, err := Derive("a1", "Two sessions both favor SQLite WAL", "p", evidence, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.EvidenceIDs) != 2 || a.EvidenceIDs[0] != "e1" || a.EvidenceIDs[1] != "e2" {
		t.Fatalf("chain = %v", a.EvidenceIDs)
	}
	if a.Confidence <= 0.5 || a.Confidence >= 1 {
		t.Fatalf("confidence = %v", a.Confidence)
	}
	if err := Verify(a, evidence); err != nil {
		t.Fatal(err)
	}
	if err := Verify(a, evidence[:1]); err == nil {
		t.Fatal("missing evidence must fail")
	}
}

func TestDeriveRejectsOverGeneralizationAndBadEvidence(t *testing.T) {
	two := []Evidence{ev("e1", "m1", "p"), ev("e2", "m2", "p")}
	if _, err := Derive("a", "SQLite is always the right choice", "p", two, 2); err == nil {
		t.Fatal("universal statement with 2 evidence must fail")
	}
	three := append(two, ev("e3", "m3", "p"))
	if _, err := Derive("a", "SQLite is always the right choice", "p", three, 2); err != nil {
		t.Fatalf("3-evidence universal should pass: %v", err)
	}
	if _, err := Derive("a", "stmt", "p", two[:1], 2); err == nil {
		t.Fatal("too few evidence must fail")
	}
	dup := []Evidence{ev("e1", "m1", "p"), ev("e1", "m2", "p")}
	if _, err := Derive("a", "stmt", "p", dup, 2); err == nil {
		t.Fatal("duplicate evidence id must fail")
	}
	repeatedMemory := []Evidence{ev("e1", "m1", "p"), ev("e2", "m1", "p")}
	if _, err := Derive("a", "stmt", "p", repeatedMemory, 2); err == nil {
		t.Fatal("repeated memory is not independent")
	}
	otherScope := []Evidence{ev("e1", "m1", "p"), ev("e2", "m2", "other")}
	if _, err := Derive("a", "stmt", "p", otherScope, 2); err == nil {
		t.Fatal("out-of-scope evidence must fail")
	}
}

func TestDeriveValidation(t *testing.T) {
	evidence := []Evidence{ev("e1", "m1", "p"), ev("e2", "m2", "p")}
	if _, err := Derive("", "s", "p", evidence, 2); err == nil {
		t.Fatal("empty id must fail")
	}
	if _, err := Derive("a", strings.Repeat("x", 600), "p", evidence, 2); err == nil {
		t.Fatal("long statement must fail")
	}
	bad := []Evidence{ev("e1", "m1", "p"), ev("e2", "m2", "p")}
	bad[0].Claim = strings.Repeat("raw ", 100)
	if _, err := Derive("a", "s", "p", bad, 2); err == nil {
		t.Fatal("raw-like claim must fail")
	}
}
