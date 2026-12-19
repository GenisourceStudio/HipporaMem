package domain

import (
	"testing"
	"time"
)

func validConsolidationRequest() ConsolidationRequest {
	scope := Scope{Type: ScopeProject, ID: "project-1"}
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	return ConsolidationRequest{
		PlanID: "plan-1", Fingerprint: "sha256:abc", IdempotencyKey: "idem-1",
		Scope: scope, Candidate: MemoryCandidate{Type:"fact", Content:"uses SQLite", Confidence:.9, Importance:.8},
		Action: ConsolidationUpdate,
		Targets: []ConsolidationTarget{{MemoryID:"mem-1", Scope:scope, ExpectedUpdatedAt:now}},
		Proposed: &MemoryCandidate{Type:"fact", Content:"uses SQLite WAL", Confidence:.9, Importance:.8},
	}
}

func TestConsolidationRequestValidateActions(t *testing.T) {
	base := validConsolidationRequest()
	if err := base.Validate(); err != nil { t.Fatalf("valid update rejected: %v", err) }
	create := base; create.Action=ConsolidationCreate; create.Targets=nil; create.Proposed=nil
	if err:=create.Validate(); err!=nil { t.Fatalf("valid create rejected: %v",err) }
	merge:=base; merge.Action=ConsolidationMerge; merge.Targets=append(merge.Targets,ConsolidationTarget{MemoryID:"mem-2",Scope:merge.Scope,ExpectedUpdatedAt:time.Now()}); merge.SurvivorID="mem-1"
	if err:=merge.Validate(); err!=nil { t.Fatalf("valid merge rejected: %v",err) }
	merge.SurvivorID="missing"; if err:=merge.Validate(); err==nil { t.Fatal("merge with unpinned survivor accepted") }
	relate:=base; relate.Action=ConsolidationRelate; relate.Proposed=nil; relate.Relations=[]ConsolidationRelation{{TargetID:"mem-1",Type:RelationRelatedTo,Weight:.5}}
	if err:=relate.Validate(); err!=nil { t.Fatalf("valid relate rejected: %v",err) }
	noop:=base; noop.Action=ConsolidationNoop; noop.Targets=nil; noop.Proposed=nil
	if err:=noop.Validate(); err!=nil { t.Fatalf("valid noop rejected: %v",err) }
	conflict:=base; conflict.Action=ConsolidationConflict; conflict.Proposed=nil
	if err:=conflict.Validate(); err!=nil { t.Fatalf("valid conflict rejected: %v",err) }
}

func TestConsolidationRequestRejectsUnsafeBoundaryInput(t *testing.T) {
	tests:=map[string]func(*ConsolidationRequest){
		"missing-idempotency":func(r *ConsolidationRequest){r.IdempotencyKey=""},
		"cross-scope":func(r *ConsolidationRequest){r.Targets[0].Scope=Scope{Type:ScopeProject,ID:"other"}},
		"missing-revision":func(r *ConsolidationRequest){r.Targets[0].ExpectedUpdatedAt=time.Time{}},
		"duplicate-target":func(r *ConsolidationRequest){r.Targets=append(r.Targets,r.Targets[0])},
		"un-pinned-relation":func(r *ConsolidationRequest){r.Action=ConsolidationRelate;r.Proposed=nil;r.Relations=[]ConsolidationRelation{{TargetID:"unknown",Type:RelationRelatedTo,Weight:.5}}},
	}
	for name,mutate:=range tests { t.Run(name,func(t *testing.T){ r:=validConsolidationRequest(); mutate(&r); if err:=r.Validate();err==nil{t.Fatal("unsafe request accepted")} }) }
}

func TestConsolidationResultValidate(t *testing.T) {
	valid:=ConsolidationResult{PlanID:"plan-1",Fingerprint:"sha256:abc",Status:ConsolidationApplied,ResultMemoryID:"mem-1",AppliedAt:time.Now()}
	if err:=valid.Validate();err!=nil{t.Fatalf("valid result rejected: %v",err)}
	valid.ResultMemoryID=""
	if err:=valid.Validate();err==nil{t.Fatal("applied result without memory ID accepted")}
}
