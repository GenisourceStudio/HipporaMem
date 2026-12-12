package domain

import (
	"testing"
	"time"

	core "hippora/internal/core/domain"
)

func validCandidate() core.MemoryCandidate {
	return core.MemoryCandidate{Type: "fact", Content: "uses SQLite", Confidence: 0.9, Importance: 0.7}
}

func validTarget(id string) TargetSnapshot {
	return TargetSnapshot{MemoryID: core.MemoryID(id), Scope: core.Scope{Type: core.ScopeProject, ID: "p1"}, UpdatedAt: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}
}

func TestDecisionValidateActions(t *testing.T) {
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	tests := []struct {
		name string
		decision Decision
		wantErr bool
	}{
		{"create", Decision{Action: ActionCreate, Confidence: 0.9}, false},
		{"update", Decision{Action: ActionUpdate, Targets: []TargetSnapshot{validTarget("m1")}, Proposed: ptrCandidate(validCandidate()), Confidence: 0.9}, false},
		{"merge", Decision{Action: ActionMerge, SurvivorID: "m1", Targets: []TargetSnapshot{validTarget("m1"), validTarget("m2")}, Proposed: ptrCandidate(validCandidate()), Confidence: 0.9}, false},
		{"relate", Decision{Action: ActionRelate, Targets: []TargetSnapshot{validTarget("m1")}, Relations: []RelationProposal{{TargetID: "m1", Type: core.RelationRefines, Weight: 0.8}}, Confidence: 0.9}, false},
		{"noop", Decision{Action: ActionNoop, Confidence: 0.9}, false},
		{"conflict", Decision{Action: ActionConflict, Targets: []TargetSnapshot{validTarget("m1")}, Confidence: 0.9}, false},
		{"create with target", Decision{Action: ActionCreate, Targets: []TargetSnapshot{validTarget("m1")}, Confidence: 0.9}, true},
		{"update without proposal", Decision{Action: ActionUpdate, Targets: []TargetSnapshot{validTarget("m1")}, Confidence: 0.9}, true},
		{"merge one target", Decision{Action: ActionMerge, SurvivorID: "m1", Targets: []TargetSnapshot{validTarget("m1")}, Proposed: ptrCandidate(validCandidate()), Confidence: 0.9}, true},
		{"relate without relation", Decision{Action: ActionRelate, Targets: []TargetSnapshot{validTarget("m1")}, Confidence: 0.9}, true},
		{"noop with target", Decision{Action: ActionNoop, Targets: []TargetSnapshot{validTarget("m1")}, Confidence: 0.9}, true},
		{"conflict with proposal", Decision{Action: ActionConflict, Targets: []TargetSnapshot{validTarget("m1")}, Proposed: ptrCandidate(validCandidate()), Confidence: 0.9}, true},
		{"unknown action", Decision{Action: "surprise", Confidence: 0.9}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.decision.Validate(scope)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDecisionRejectsCrossScopeAndStaleUnpinnedTargets(t *testing.T) {
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	decision := Decision{Action: ActionUpdate, Targets: []TargetSnapshot{validTarget("m1")}, Proposed: ptrCandidate(validCandidate()), Confidence: 0.8}
	decision.Targets[0].Scope = core.Scope{Type: core.ScopeProject, ID: "p2"}
	if err := decision.Validate(scope); err == nil {
		t.Fatal("cross-scope target should be rejected")
	}
	decision.Targets[0] = validTarget("m1")
	decision.Targets[0].UpdatedAt = time.Time{}
	if err := decision.Validate(scope); err == nil {
		t.Fatal("target without revision snapshot should be rejected")
	}
}

func TestDecisionRejectsUnpinnedRelationTarget(t *testing.T) {
	scope := core.Scope{Type: core.ScopePersonal}
	decision := Decision{Action: ActionRelate, Targets: []TargetSnapshot{{
		MemoryID: "m1", Scope: scope, UpdatedAt: time.Now(),
	}}, Relations: []RelationProposal{{TargetID: "m2", Type: core.RelationRelatedTo, Weight: 0.5}}, Confidence: 0.7}
	if err := decision.Validate(scope); err == nil {
		t.Fatal("relation to an unpinned target should be rejected")
	}
}

func TestDecisionRejectsDuplicateTargetsAndInvalidConfidence(t *testing.T) {
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	decision := Decision{Action: ActionMerge, SurvivorID: "m1", Targets: []TargetSnapshot{validTarget("m1"), validTarget("m1")}, Proposed: ptrCandidate(validCandidate()), Confidence: 0.8}
	if err := decision.Validate(scope); err == nil {
		t.Fatal("duplicate targets should be rejected")
	}
	decision.Targets = []TargetSnapshot{validTarget("m1"), validTarget("m2")}
	decision.SurvivorID = "m1"
	decision.Confidence = 1.1
	if err := decision.Validate(scope); err == nil {
		t.Fatal("confidence above one should be rejected")
	}
}

func TestPlanValidation(t *testing.T) {
	scope := core.Scope{Type: core.ScopePersonal}
	plan := Plan{
		ID: "plan-1", Scope: scope, Candidate: validCandidate(),
		Decision: Decision{Action: ActionCreate, Confidence: 0.8},
		CreatedAt: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
	}
	if err := plan.Validate(); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
	plan.ID = ""
	if err := plan.Validate(); err == nil {
		t.Fatal("plan without ID should be rejected")
	}
	plan.ID = "plan-1"
	plan.CreatedAt = time.Time{}
	if err := plan.Validate(); err == nil {
		t.Fatal("plan without creation time should be rejected")
	}
}

func ptrCandidate(candidate core.MemoryCandidate) *core.MemoryCandidate { return &candidate }


func TestMergeRequiresExplicitTargetSurvivor(t *testing.T) {
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	base := Decision{Action: ActionMerge, Targets: []TargetSnapshot{validTarget("m1"), validTarget("m2")}, Proposed: ptrCandidate(validCandidate()), Confidence: .8}
	if err := base.Validate(scope); err == nil { t.Fatal("merge without survivor must fail") }
	base.SurvivorID = "missing"
	if err := base.Validate(scope); err == nil { t.Fatal("survivor outside targets must fail") }
	base.SurvivorID = "m1"
	if err := base.Validate(scope); err != nil { t.Fatalf("valid survivor rejected: %v", err) }
	base.Action = ActionUpdate
	base.Targets = []TargetSnapshot{validTarget("m1")}
	if err := base.Validate(scope); err == nil { t.Fatal("non-merge decision must reject survivor") }
}

func TestPlanFingerprintNormalizesTargetAndRelationOrdering(t *testing.T) {
	scope := core.Scope{Type: core.ScopeProject, ID: "p1"}
	p1 := Plan{ID:"plan-a", Scope:scope, Candidate:validCandidate(), CreatedAt:time.Date(2026,12,10,0,0,0,0,time.UTC),
		Decision:Decision{Action:ActionMerge, SurvivorID:"m1", Targets:[]TargetSnapshot{validTarget("m1"),validTarget("m2")}, Proposed:ptrCandidate(validCandidate()), Confidence:.8}}
	p2 := p1
	p2.ID = "plan-b"
	p2.CreatedAt = p2.CreatedAt.Add(time.Hour)
	p2.Decision.Targets = []TargetSnapshot{validTarget("m2"),validTarget("m1")}
	f1, err := p1.Fingerprint(); if err != nil { t.Fatal(err) }
	f2, err := p2.Fingerprint(); if err != nil { t.Fatal(err) }
	if f1 != f2 { t.Fatalf("equivalent plans have different fingerprints: %s != %s", f1, f2) }
	p2.Decision.SurvivorID = "m2"
	f3, err := p2.Fingerprint(); if err != nil { t.Fatal(err) }
	if f1 == f3 { t.Fatal("different survivor must change fingerprint") }
}
