package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func TestConsolidationCreateAndRelateAreAtomic(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "consolidation.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	var next atomic.Uint64
	ids := func() (string, error) { return fmt.Sprintf("consolidation-%d", next.Add(1)), nil }
	executor := application.NewConsolidationExecutor(store, ids)
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-1"}
	target := domain.Memory{ID:"existing", Type:"fact", Content:"known fact", Scope:scope, Importance:.5, Confidence:.9, Status:domain.MemoryActive, CreatedAt:time.Now().UTC(), UpdatedAt:time.Now().UTC()}
	if err := store.CreateMemory(ctx, target); err != nil { t.Fatal(err) }

	create := domain.ConsolidationRequest{PlanID:"plan-create", Fingerprint:"fp-create", IdempotencyKey:"consolidate/create",
		Scope:scope, Candidate:domain.MemoryCandidate{Type:"fact",Content:"new fact",Confidence:.9,Importance:.7}, Action:domain.ConsolidationCreate}
	created, err := executor.ExecuteConsolidation(ctx, create)
	if err != nil { t.Fatalf("create: %v", err) }
	if created.Status != domain.ConsolidationApplied || created.ResultMemoryID == "" { t.Fatalf("unexpected result: %+v", created) }

	relate := domain.ConsolidationRequest{PlanID:"plan-relate", Fingerprint:"fp-relate", IdempotencyKey:"consolidate/relate",
		Scope:scope, Candidate:domain.MemoryCandidate{Type:"fact",Content:"related fact",Confidence:.9,Importance:.6}, Action:domain.ConsolidationRelate,
		Targets:[]domain.ConsolidationTarget{{MemoryID:target.ID,Scope:scope,ExpectedUpdatedAt:target.UpdatedAt}},
		Relations:[]domain.ConsolidationRelation{{TargetID:target.ID,Type:domain.RelationRelatedTo,Weight:.8}}}
	related, err := executor.ExecuteConsolidation(ctx, relate)
	if err != nil { t.Fatalf("relate: %v", err) }
	rels, err := store.ListRelationsFrom(ctx, related.ResultMemoryID, 10)
	if err != nil { t.Fatal(err) }
	if len(rels) != 1 || rels[0].To != target.ID { t.Fatalf("unexpected relations: %+v", rels) }
	if _, err := store.FindOperationByIdempotencyKey(ctx, relate.IdempotencyKey); err != nil { t.Fatalf("missing consolidation ledger: %v", err) }
}

func TestConsolidationMergeAndStalePlanRollback(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "merge.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-merge"}
	now := time.Now().UTC()
	for _, id := range []string{"survivor","duplicate"} {
		if err := store.CreateMemory(ctx, domain.Memory{ID:domain.MemoryID(id),Type:"fact",Content:id,Scope:scope,Importance:.5,Confidence:.8,Status:domain.MemoryActive,CreatedAt:now,UpdatedAt:now}); err != nil { t.Fatal(err) }
	}
	var next atomic.Uint64
	ids := func() (string,error) { return fmt.Sprintf("merge-op-%d",next.Add(1)),nil }
	executor := application.NewConsolidationExecutor(store,ids)
	proposed := domain.MemoryCandidate{Type:"fact",Content:"canonical merged fact",Importance:.9,Confidence:.95}
	req := domain.ConsolidationRequest{PlanID:"merge-plan",Fingerprint:"merge-fp",IdempotencyKey:"merge/key",Scope:scope,Action:domain.ConsolidationMerge,
		Candidate:domain.MemoryCandidate{Type:"fact",Content:"input",Importance:.5,Confidence:.8},
		Targets:[]domain.ConsolidationTarget{{MemoryID:"survivor",Scope:scope,ExpectedUpdatedAt:now},{MemoryID:"duplicate",Scope:scope,ExpectedUpdatedAt:now}},
		SurvivorID:"survivor",Proposed:&proposed}
	result,err:=executor.ExecuteConsolidation(ctx,req)
	if err!=nil { t.Fatal(err) }
	if result.ResultMemoryID!="survivor" { t.Fatalf("survivor = %q",result.ResultMemoryID) }
	survivor,_:=store.GetMemory(ctx,"survivor")
	duplicate,_:=store.GetMemory(ctx,"duplicate")
	if survivor.Content!=proposed.Content || duplicate.Status!=domain.MemoryArchived { t.Fatalf("merge state: survivor=%+v duplicate=%+v",survivor,duplicate) }

	stale:=req
	stale.PlanID="stale-plan"; stale.Fingerprint="stale-fp"; stale.IdempotencyKey="merge/stale"
	stale.Targets=[]domain.ConsolidationTarget{{MemoryID:"survivor",Scope:scope,ExpectedUpdatedAt:now},{MemoryID:"duplicate",Scope:scope,ExpectedUpdatedAt:now}}
	_,err=executor.ExecuteConsolidation(ctx,stale)
	if !errors.Is(err,application.ErrStaleConsolidationPlan) { t.Fatalf("stale error = %v",err) }
	if _,err:=store.FindOperationByIdempotencyKey(ctx,stale.IdempotencyKey); !errors.Is(err,ports.ErrNotFound) { t.Fatalf("stale operation must roll back, got %v",err) }
}

func TestConsolidationNoopAndConflictDoNotMutateCanonicalData(t *testing.T) {
	ctx:=context.Background()
	store,err:=sqlitecore.Open(ctx,filepath.Join(t.TempDir(),"decisions.db")); if err!=nil { t.Fatal(err) }; defer store.Close()
	scope:=domain.Scope{Type:domain.ScopePersonal}
	var next atomic.Uint64
	executor:=application.NewConsolidationExecutor(store,func()(string,error){return fmt.Sprintf("decision-%d",next.Add(1)),nil})
	noop:=domain.ConsolidationRequest{PlanID:"noop",Fingerprint:"noop-fp",IdempotencyKey:"noop/key",Scope:scope,Candidate:domain.MemoryCandidate{Type:"fact",Content:"candidate",Confidence:.5,Importance:.5},Action:domain.ConsolidationNoop}
	result,err:=executor.ExecuteConsolidation(ctx,noop); if err!=nil { t.Fatal(err) }
	if result.Status!=domain.ConsolidationNoChange { t.Fatalf("noop result: %+v",result) }
	memories,err:=store.ListMemoriesForVectorIndex(ctx,"",10); if err!=nil { t.Fatal(err) }; if len(memories)!=0 { t.Fatalf("noop created canonical memories: %+v",memories) }

	conflictTarget:=domain.Memory{ID:"conflict-target",Type:"fact",Content:"unchanged",Scope:scope,Importance:.5,Confidence:.8,Status:domain.MemoryActive,CreatedAt:time.Now().UTC(),UpdatedAt:time.Now().UTC()}
	if err:=store.CreateMemory(ctx,conflictTarget); err!=nil { t.Fatal(err) }
	conflict:=domain.ConsolidationRequest{PlanID:"conflict",Fingerprint:"conflict-fp",IdempotencyKey:"conflict/key",Scope:scope,Candidate:domain.MemoryCandidate{Type:"fact",Content:"candidate",Confidence:.5,Importance:.5},Action:domain.ConsolidationConflict,Targets:[]domain.ConsolidationTarget{{MemoryID:conflictTarget.ID,Scope:scope,ExpectedUpdatedAt:conflictTarget.UpdatedAt}}}
	conflictResult,err:=executor.ExecuteConsolidation(ctx,conflict); if err!=nil { t.Fatal(err) }; if conflictResult.Status!=domain.ConsolidationNeedsReview { t.Fatalf("conflict result: %+v",conflictResult) }
	unchanged,err:=store.GetMemory(ctx,conflictTarget.ID); if err!=nil { t.Fatal(err) }; if unchanged.Content!="unchanged" { t.Fatalf("conflict mutated canonical memory: %+v",unchanged) }
}

func TestConsolidationIdempotencyReplayAndConflict(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "replay.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	var next atomic.Uint64
	executor := application.NewConsolidationExecutor(store, func() (string, error) {
		return fmt.Sprintf("replay-%d", next.Add(1)), nil
	})
	scope := domain.Scope{Type: domain.ScopePersonal}
	req := domain.ConsolidationRequest{
		PlanID: "stable-plan", Fingerprint: "stable-fingerprint", IdempotencyKey: "stable/key",
		Scope: scope, Candidate: domain.MemoryCandidate{Type: "fact", Content: "one canonical fact", Confidence: .9, Importance: .7},
		Action: domain.ConsolidationCreate,
	}
	first, err := executor.ExecuteConsolidation(ctx, req)
	if err != nil { t.Fatal(err) }
	second, err := executor.ExecuteConsolidation(ctx, req)
	if err != nil { t.Fatalf("same request replay failed: %v", err) }
	if first.ResultMemoryID != second.ResultMemoryID || first.AppliedAt != second.AppliedAt || first.Status != second.Status {
		t.Fatalf("replay changed result: first=%+v second=%+v", first, second)
	}
	memories, err := store.ListMemoriesForVectorIndex(ctx, "", 10)
	if err != nil { t.Fatal(err) }
	if len(memories) != 1 { t.Fatalf("replay created duplicate memories: %d", len(memories)) }

	conflicting := req
	conflicting.Fingerprint = "different-fingerprint"
	_, err = executor.ExecuteConsolidation(ctx, conflicting)
	if !errors.Is(err, ports.ErrIdempotencyConflict) { t.Fatalf("same key with different fingerprint error = %v", err) }
	memories, err = store.ListMemoriesForVectorIndex(ctx, "", 10)
	if err != nil { t.Fatal(err) }
	if len(memories) != 1 { t.Fatalf("conflict mutated canonical data: %d memories", len(memories)) }
}

func TestConsolidationNoopAndConflictAreRecordedAndReplayable(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "decision-replay.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	var next atomic.Uint64
	executor := application.NewConsolidationExecutor(store, func() (string, error) {
		return fmt.Sprintf("decision-replay-%d", next.Add(1)), nil
	})
	scope := domain.Scope{Type: domain.ScopePersonal}
	for _, action := range []domain.ConsolidationAction{domain.ConsolidationNoop, domain.ConsolidationConflict} {
		req := domain.ConsolidationRequest{
			PlanID: string(action) + "-plan", Fingerprint: string(action) + "-fp",
			IdempotencyKey: string(action) + "/key", Scope: scope,
			Candidate: domain.MemoryCandidate{Type: "fact", Content: "candidate", Confidence: .5, Importance: .5},
			Action: action,
		}
		if action == domain.ConsolidationConflict {
			target := domain.Memory{ID: "review-target", Type: "fact", Content: "existing", Scope: scope,
				Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
			if err := store.CreateMemory(ctx, target); err != nil { t.Fatal(err) }
			req.Targets = []domain.ConsolidationTarget{{MemoryID: target.ID, Scope: scope, ExpectedUpdatedAt: target.UpdatedAt}}
		}
		first, err := executor.ExecuteConsolidation(ctx, req)
		if err != nil { t.Fatalf("%s first execution: %v", action, err) }
		second, err := executor.ExecuteConsolidation(ctx, req)
		if err != nil { t.Fatalf("%s replay: %v", action, err) }
		if first.Status != second.Status || first.PlanID != second.PlanID || first.AppliedAt != second.AppliedAt {
			t.Fatalf("%s replay mismatch: first=%+v second=%+v", action, first, second)
		}
		op, err := store.FindOperationByIdempotencyKey(ctx, req.IdempotencyKey)
		if err != nil { t.Fatalf("%s ledger missing: %v", action, err) }
		if op.TargetMemoryID != "" || op.ResultObjectID != "consolidation:none" || op.PlanID != req.PlanID || op.ResultStatus != first.Status {
			t.Fatalf("%s ledger does not preserve non-applied result: %+v", action, op)
		}
	}
}
