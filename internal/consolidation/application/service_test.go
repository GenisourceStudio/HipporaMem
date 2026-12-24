package application

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	core "hippora/internal/core/domain"
	coreports "hippora/internal/core/ports"
	consolidation "hippora/internal/consolidation/domain"
	"hippora/internal/consolidation/lineage"
	consolidationports "hippora/internal/consolidation/ports"
	"hippora/internal/consolidation/adapters/sqliteplan"
)

type fakeMatcher struct { memories []core.Memory; request consolidationports.MatchRequest; err error }
func (f *fakeMatcher) FindSimilar(_ context.Context, request consolidationports.MatchRequest) ([]core.Memory,error) {
	f.request=request
	return f.memories,f.err
}
type fakeAdjudicator struct { decision consolidation.Decision; request consolidationports.AdjudicationRequest; err error }
func (f *fakeAdjudicator) Adjudicate(_ context.Context, request consolidationports.AdjudicationRequest) (consolidation.Decision,error) {
	f.request=request
	return f.decision,f.err
}
type fakeExecutor struct { request core.ConsolidationRequest; result core.ConsolidationResult; err error }
func (f *fakeExecutor) ExecuteConsolidation(_ context.Context, request core.ConsolidationRequest) (core.ConsolidationResult,error) {
	f.request=request
	return f.result,f.err
}
func fixture() (core.Scope, core.MemoryCandidate, core.Memory, consolidation.Decision) {
	scope:=core.Scope{Type:core.ScopeProject,ID:"hippora"}
	now:=time.Date(2026,12,10,10,0,0,0,time.UTC)
	candidate:=core.MemoryCandidate{Type:"project_fact",Content:"HipporaMem uses SQLite WAL",Confidence:.95,Importance:.8}
	target:=core.Memory{ID:"mem-1",Type:"project_fact",Content:"HipporaMem uses SQLite",Scope:scope,Importance:.7,Confidence:.9,Status:core.MemoryActive,CreatedAt:now,UpdatedAt:now}
	proposed:=core.MemoryCandidate{Type:"project_fact",Content:"HipporaMem uses SQLite WAL mode",Confidence:.96,Importance:.85}
	decision:=consolidation.Decision{Action:consolidation.ActionUpdate,Targets:[]consolidation.TargetSnapshot{{MemoryID:target.ID,Scope:scope,UpdatedAt:now}},Proposed:&proposed,Confidence:.92,Rationale:"Adds a durable implementation detail."}
	return scope,candidate,target,decision
}
func newFixtureService(t *testing.T, decision consolidation.Decision) (*Service,*fakeMatcher,*fakeAdjudicator,*fakeExecutor) {
	t.Helper()
	scope,candidate,target,_:=fixture()
	matcher:=&fakeMatcher{memories:[]core.Memory{target}}
	adjudicator:=&fakeAdjudicator{decision:decision}
	planID:=stablePlanID("request-1")
	plan:=consolidation.Plan{ID:planID,Scope:scope,Candidate:candidate,Decision:decision,CreatedAt:time.Date(2026,12,10,11,0,0,0,time.UTC)}
	fingerprint,err:=plan.Fingerprint(); if err!=nil { t.Fatal(err) }
	executor:=&fakeExecutor{result:core.ConsolidationResult{PlanID:planID,Fingerprint:fingerprint,Status:core.ConsolidationApplied,ResultMemoryID:"mem-1",AppliedAt:time.Date(2026,12,10,11,0,0,0,time.UTC)}}
	service,err:=NewService(matcher,adjudicator,executor,Options{MatchLimit:8,MinConfidence:.7,Now:func()time.Time{return time.Date(2026,12,10,11,0,0,0,time.UTC)}})
	if err!=nil { t.Fatal(err) }
	return service,matcher,adjudicator,executor
}
func TestConsolidateRunsMatcherAdjudicatorAndCoreExecutor(t *testing.T) {
	scope,candidate,_,decision:=fixture()
	service,matcher,adjudicator,executor:=newFixtureService(t,decision)
	got,err:=service.Consolidate(context.Background(),scope,candidate,"request-1")
	if err!=nil { t.Fatal(err) }
	if matcher.request.Scope!=scope || matcher.request.Limit!=8 { t.Fatalf("matcher request: %+v",matcher.request) }
	if len(adjudicator.request.Candidates)!=1 || adjudicator.request.Candidates[0].ID!="mem-1" { t.Fatalf("adjudicator candidates: %+v",adjudicator.request.Candidates) }
	if executor.request.Action!=core.ConsolidationUpdate || executor.request.PlanID!=stablePlanID("request-1") { t.Fatalf("Core request: %+v",executor.request) }
	if executor.request.IdempotencyKey!=got.Plan.ID || executor.request.Fingerprint=="" || executor.request.Proposed==nil { t.Fatalf("incomplete Core request: %+v",executor.request) }
	if got.Execution.ResultMemoryID!="mem-1" || got.Plan.ID!=executor.request.PlanID { t.Fatalf("unexpected result: %+v",got) }
}
func TestConsolidateRejectsLowConfidenceBeforeCoreWrite(t *testing.T) {
	scope,candidate,_,decision:=fixture(); decision.Confidence=.2
	service,_,_,executor:=newFixtureService(t,decision)
	_,err:=service.Consolidate(context.Background(),scope,candidate,"request-1")
	if !errors.Is(err,ErrLowConfidence) { t.Fatalf("error = %v, want ErrLowConfidence",err) }
	if executor.request.PlanID!="" { t.Fatal("low-confidence decision reached Core executor") }
}
func TestConsolidateRejectsCrossScopeMatcherResult(t *testing.T) {
	scope,candidate,target,decision:=fixture()
	target.Scope=core.Scope{Type:core.ScopeProject,ID:"other"}
	matcher:=&fakeMatcher{memories:[]core.Memory{target}}
	adjudicator:=&fakeAdjudicator{decision:decision}
	executor:=&fakeExecutor{}
	service,err:=NewService(matcher,adjudicator,executor,Options{})
	if err!=nil { t.Fatal(err) }
	_,err=service.Consolidate(context.Background(),scope,candidate,"key")
	if !errors.Is(err,ErrUnsafeMatchSet) { t.Fatalf("error = %v, want ErrUnsafeMatchSet",err) }
	if len(adjudicator.request.Candidates)!=0 || executor.request.PlanID!="" { t.Fatal("unsafe matcher result advanced through pipeline") }
}
func TestPreparedPlanCanBeReplayedWithoutReAdjudication(t *testing.T) {
	scope,candidate,_,decision:=fixture()
	service,matcher,_,executor:=newFixtureService(t,decision)
	plan,err:=service.Prepare(context.Background(),scope,candidate,"same-key")
	if err!=nil { t.Fatal(err) }
	retryPlan:=consolidation.Plan{ID:stablePlanID("same-key"),Scope:scope,Candidate:candidate,Decision:decision,CreatedAt:plan.CreatedAt}
	fingerprint,err:=retryPlan.Fingerprint(); if err!=nil { t.Fatal(err) }
	executor.result=core.ConsolidationResult{PlanID:retryPlan.ID,Fingerprint:fingerprint,Status:core.ConsolidationApplied,ResultMemoryID:"mem-1",AppliedAt:time.Date(2026,12,10,11,0,0,0,time.UTC)}
	first,err:=service.ExecutePlan(context.Background(),plan,"same-key"); if err!=nil { t.Fatal(err) }
	second,err:=service.ExecutePlan(context.Background(),plan,"same-key"); if err!=nil { t.Fatal(err) }
	if first.Plan.ID!=second.Plan.ID || executor.request.PlanID!=first.Plan.ID { t.Fatalf("plan ID changed across retries: %q / %q",first.Plan.ID,second.Plan.ID) }
	if first.Execution.Fingerprint!=second.Execution.Fingerprint { t.Fatal("fingerprint changed across plan replay") }
	if matcher.request.Limit!=8 { t.Fatalf("unexpected matcher limit: %d",matcher.request.Limit) }
}
func TestExecutePlanRejectsDifferentIdempotencyKey(t *testing.T) {
	scope,candidate,_,decision:=fixture()
	service,_,_,_:=newFixtureService(t,decision)
	plan,err:=service.Prepare(context.Background(),scope,candidate,"original-key")
	if err!=nil { t.Fatal(err) }
	if _,err:=service.ExecutePlan(context.Background(),plan,"different-key"); !errors.Is(err,ErrPlanKeyMismatch) {
		t.Fatalf("error = %v, want ErrPlanKeyMismatch",err)
	}
}
func TestConsolidatePropagatesMatcherAdjudicatorAndExecutorErrors(t *testing.T) {
	scope,candidate,_,decision:=fixture()
	t.Run("matcher",func(t *testing.T){
		service,matcher,_,_:=newFixtureService(t,decision); matcher.err=errors.New("retrieval down")
		_,err:=service.Consolidate(context.Background(),scope,candidate,"key"); if err==nil { t.Fatal("expected matcher error") }
	})
	t.Run("adjudicator",func(t *testing.T){
		service,_,adjudicator,_:=newFixtureService(t,decision); adjudicator.err=errors.New("provider down")
		_,err:=service.Consolidate(context.Background(),scope,candidate,"key"); if err==nil { t.Fatal("expected adjudicator error") }
	})
	t.Run("executor",func(t *testing.T){
		service,_,_,executor:=newFixtureService(t,decision); executor.err=coreports.ErrIdempotencyConflict
		_,err:=service.Consolidate(context.Background(),scope,candidate,"key"); if !errors.Is(err,coreports.ErrIdempotencyConflict) { t.Fatalf("error = %v",err) }
	})
}

func TestExecutePlanMarksPersistedPlanStaleWhenCoreRejectsRevision(t *testing.T) {
	ctx := context.Background()
	scope, candidate, target, decision := fixture()
	repository, err := sqliteplan.Open(ctx, filepath.Join(t.TempDir(), "plans.db"))
	if err != nil { t.Fatal(err) }
	defer repository.Close()
	matcher := &fakeMatcher{memories: []core.Memory{target}}
	adjudicator := &fakeAdjudicator{decision: decision}
	executor := &fakeExecutor{err: coreports.ErrStaleConsolidationPlan}
	service, err := NewService(matcher, adjudicator, executor, Options{
		PlanRepository: repository,
		Now: func() time.Time { return time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC) },
	})
	if err != nil { t.Fatal(err) }
	plan, err := service.Prepare(ctx, scope, candidate, "stale-key")
	if err != nil { t.Fatal(err) }
	if _, err := service.ExecutePlan(ctx, plan, "stale-key"); !errors.Is(err, coreports.ErrStaleConsolidationPlan) {
		t.Fatalf("error = %v, want stale-plan error", err)
	}
	record, err := service.GetPlan(ctx, plan.ID)
	if err != nil { t.Fatal(err) }
	if record.Status != consolidation.PlanStale {
		t.Fatalf("plan status = %s, want stale", record.Status)
	}
}

func TestRequireApprovalPolicyBlocksUntilHumanApproval(t *testing.T) {
	ctx := context.Background()
	scope, candidate, target, decision := fixture()
	repository, err := sqliteplan.Open(ctx, filepath.Join(t.TempDir(), "plans.db"))
	if err != nil { t.Fatal(err) }
	defer repository.Close()
	now := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	matcher := &fakeMatcher{memories: []core.Memory{target}}
	adjudicator := &fakeAdjudicator{decision: decision}
	executor := &fakeExecutor{}
	service, err := NewService(matcher, adjudicator, executor, Options{
		PlanRepository: repository,
		ExecutionPolicy: consolidationports.RequireHumanApproval{},
		Now: func() time.Time { return now },
	})
	if err != nil { t.Fatal(err) }
	plan, err := service.Prepare(ctx, scope, candidate, "approval-key")
	if err != nil { t.Fatal(err) }
	fingerprint, err := plan.Fingerprint()
	if err != nil { t.Fatal(err) }
	executor.result = core.ConsolidationResult{
		PlanID: plan.ID, Fingerprint: fingerprint, Status: core.ConsolidationApplied,
		ResultMemoryID: target.ID, AppliedAt: now,
	}
	if _, err := service.ExecutePlan(ctx, plan, "approval-key"); !errors.Is(err, consolidationports.ErrApprovalRequired) {
		t.Fatalf("unapproved execution error = %v, want ErrApprovalRequired", err)
	}
	if executor.request.PlanID != "" { t.Fatal("unapproved plan reached Core executor") }
	if _, err := service.ApprovePlan(ctx, plan.ID, "reviewer-1"); err != nil { t.Fatal(err) }
	if _, err := service.ExecutePlan(ctx, plan, "approval-key"); err != nil { t.Fatalf("approved execution failed: %v", err) }
	record, err := service.GetPlan(ctx, plan.ID)
	if err != nil { t.Fatal(err) }
	if record.Status != consolidation.PlanApplied || record.ApprovedBy != "reviewer-1" {
		t.Fatalf("unexpected final lifecycle record: %+v", record)
	}
}

func TestExecutePersistedPlanRecoversWithoutOriginalCallerKey(t *testing.T) {
	ctx := context.Background()
	scope,candidate,target,decision := fixture()
	repository,err := sqliteplan.Open(ctx,filepath.Join(t.TempDir(),"plans.db"))
	if err != nil { t.Fatal(err) }
	defer repository.Close()
	now := time.Date(2026,12,10,14,0,0,0,time.UTC)
	matcher := &fakeMatcher{memories:[]core.Memory{target}}
	adjudicator := &fakeAdjudicator{decision:decision}
	executor := &fakeExecutor{}
	service,err := NewService(matcher,adjudicator,executor,Options{
		PlanRepository:repository,
		Now:func() time.Time { return now },
	})
	if err != nil { t.Fatal(err) }
	plan,err := service.Prepare(ctx,scope,candidate,"caller-generated-key")
	if err != nil { t.Fatal(err) }
	fingerprint,err := plan.Fingerprint()
	if err != nil { t.Fatal(err) }
	executor.result = core.ConsolidationResult{PlanID:plan.ID,Fingerprint:fingerprint,Status:core.ConsolidationApplied,ResultMemoryID:target.ID,AppliedAt:now}
	result,err := service.ExecutePersistedPlan(ctx,plan.ID)
	if err != nil { t.Fatalf("recovery execution failed: %v",err) }
	if result.Execution.PlanID != plan.ID || executor.request.IdempotencyKey != plan.ID {
		t.Fatalf("recovery did not use stable plan identity: result=%+v request=%+v",result,executor.request)
	}
	record,err := service.GetPlan(ctx,plan.ID)
	if err != nil { t.Fatal(err) }
	if record.Status != consolidation.PlanApplied { t.Fatalf("status=%s, want applied",record.Status) }
	events,err := service.GetPlanEvents(ctx,plan.ID,20)
	if err != nil { t.Fatal(err) }
	seenRecovery,seenApplied := false,false
	for _,event := range events {
		if event.Type == consolidation.PlanEventRecoveryAttempted { seenRecovery = true }
		if event.Type == consolidation.PlanEventApplied { seenApplied = true }
	}
	if !seenRecovery || !seenApplied { t.Fatalf("missing recovery/applied audit events: %+v",events) }
}

func TestExecutePlanRecordsLineageWhenRecorderConfigured(t *testing.T) {
	scope,candidate,_,decision:=fixture()
	store:=lineage.NewStore()
	planID:=stablePlanID("lineage-key")
	plan:=consolidation.Plan{ID:planID,Scope:scope,Candidate:candidate,Decision:decision,CreatedAt:time.Date(2026,12,10,11,0,0,0,time.UTC)}
	fingerprint,err:=plan.Fingerprint(); if err!=nil { t.Fatal(err) }
	executor:=&fakeExecutor{result:core.ConsolidationResult{PlanID:planID,Fingerprint:fingerprint,Status:core.ConsolidationApplied,ResultMemoryID:"derived-1",AppliedAt:time.Date(2026,12,10,11,0,0,0,time.UTC)}}
	service,err:=NewService(&fakeMatcher{},&fakeAdjudicator{decision:decision},executor,Options{
		MatchLimit:8,MinConfidence:.7,Now:func()time.Time{return time.Date(2026,12,10,11,0,0,0,time.UTC)},Lineage:store,
	})
	if err!=nil { t.Fatal(err) }
	if _,err:=service.ExecutePlan(context.Background(),plan,"lineage-key"); err!=nil { t.Fatal(err) }
	records,err:=store.ByDerived(context.Background(),"derived-1")
	if err!=nil || len(records)!=1 { t.Fatalf("lineage = %+v err=%v",records,err) }
	if records[0].PlanID!=planID || records[0].Fingerprint!=fingerprint { t.Fatalf("lineage record = %+v",records[0]) }
	if len(records[0].SourceMemories)==0 { t.Fatal("lineage has no source memories") }
}
