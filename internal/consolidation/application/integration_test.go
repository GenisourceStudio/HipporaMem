package application_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	coreapp "hippora/internal/core/application"
	core "hippora/internal/core/domain"
	consolidation "hippora/internal/consolidation/domain"
	consolidationapp "hippora/internal/consolidation/application"
	consolidationports "hippora/internal/consolidation/ports"
	"hippora/internal/consolidation/adapters/coreretrieval"
)

type integrationAdjudicator struct{}
func (integrationAdjudicator) Adjudicate(_ context.Context, request consolidationports.AdjudicationRequest) (consolidation.Decision,error) {
	if len(request.Candidates)!=1 { return consolidation.Decision{},nil }
	target:=request.Candidates[0]
	proposed:=core.MemoryCandidate{Type:target.Type,Content:"HipporaMem persists canonical memory in SQLite WAL mode.",Confidence:.98,Importance:.9}
	return consolidation.Decision{
		Action:consolidation.ActionUpdate,
		Targets:[]consolidation.TargetSnapshot{{MemoryID:target.ID,Scope:target.Scope,UpdatedAt:target.UpdatedAt}},
		Proposed:&proposed,Confidence:.95,Rationale:"The candidate adds a storage implementation detail.",
	},nil
}

func TestConsolidationApplicationUsesRealRetrievalAndAtomicCoreExecutor(t *testing.T) {
	ctx:=context.Background()
	store,err:=sqlitecore.Open(ctx,filepath.Join(t.TempDir(),"consolidation-app.db"))
	if err!=nil { t.Fatal(err) }
	defer store.Close()

	scope:=core.Scope{Type:core.ScopeProject,ID:"hippora-app-integration"}
	now:=time.Date(2026,12,10,10,0,0,0,time.UTC)
	target:=core.Memory{
		ID:"integration-target",Type:"project_fact",
		Content:"HipporaMem persists canonical memory in SQLite.",
		Scope:scope,Importance:.8,Confidence:.9,Status:core.MemoryActive,
		CreatedAt:now,UpdatedAt:now,
	}
	if err:=store.CreateMemory(ctx,target);err!=nil { t.Fatal(err) }

	retrieval:=coreapp.NewRetrievalService(store)
	matcher,err:=coreretrieval.NewMatcher(retrieval)
	if err!=nil { t.Fatal(err) }
	executor:=coreapp.NewConsolidationExecutor(store,nil)
	service,err:=consolidationapp.NewService(matcher,integrationAdjudicator{},executor,consolidationapp.Options{
		MatchLimit:5,MinConfidence:.7,
		Now:func()time.Time{return now.Add(time.Minute)},
	})
	if err!=nil { t.Fatal(err) }

	candidate:=core.MemoryCandidate{
		Type:"project_fact",
		Content:"HipporaMem canonical memory uses SQLite WAL mode.",
		Confidence:.96,Importance:.85,
	}
	result,err:=service.Consolidate(ctx,scope,candidate,"pi-session-event:integration-1")
	if err!=nil { t.Fatalf("run consolidation application: %v",err) }
	if result.Execution.Status!=core.ConsolidationApplied || result.Execution.ResultMemoryID!=target.ID {
		t.Fatalf("unexpected consolidation result: %+v",result.Execution)
	}
	updated,err:=store.GetMemory(ctx,target.ID)
	if err!=nil { t.Fatal(err) }
	if updated.Content!="HipporaMem persists canonical memory in SQLite WAL mode." {
		t.Fatalf("Core canonical memory was not updated: %q",updated.Content)
	}
	if !updated.UpdatedAt.After(target.UpdatedAt) {
		t.Fatalf("updated timestamp did not advance: before=%s after=%s",target.UpdatedAt,updated.UpdatedAt)
	}
}
