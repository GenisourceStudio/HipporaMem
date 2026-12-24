package application_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqliteagent"
	"hippora/internal/adapters/sqlitecore"
	piadapter "hippora/internal/agent/adapters/pi"
	agentapp "hippora/internal/agent/application"
	agentruntime "hippora/internal/agent/runtime"
	coreapp "hippora/internal/core/application"
	core "hippora/internal/core/domain"
	"hippora/internal/core/ports"
	"hippora/internal/domainpolicy/builtin/project"
	consolidation "hippora/internal/consolidation/domain"
	consolidationapp "hippora/internal/consolidation/application"
	consolidationports "hippora/internal/consolidation/ports"
	"hippora/internal/consolidation/adapters/coreretrieval"
)

type piFixtureExtractor struct { candidates []core.MemoryCandidate }
func (f piFixtureExtractor) Extract(_ context.Context,_ core.MemoryExtractionRequest)([]core.MemoryCandidate,error) {
	return append([]core.MemoryCandidate(nil),f.candidates...),nil
}
var _ ports.MemoryExtractor = piFixtureExtractor{}

type piFlowAdjudicator struct{}
func (piFlowAdjudicator) Adjudicate(_ context.Context,request consolidationports.AdjudicationRequest)(consolidation.Decision,error) {
	if len(request.Candidates)==0 { return consolidation.Decision{Action:consolidation.ActionCreate,Confidence:.95},nil }
	target:=request.Candidates[0]
	proposed:=core.MemoryCandidate{Type:target.Type,Content:"HipporaMem stores durable project memory in SQLite WAL mode.",Confidence:.98,Importance:.9}
	return consolidation.Decision{
		Action:consolidation.ActionUpdate,
		Targets:[]consolidation.TargetSnapshot{{MemoryID:target.ID,Scope:target.Scope,UpdatedAt:target.UpdatedAt}},
		Proposed:&proposed,Confidence:.96,Rationale:"The new candidate adds the WAL storage detail.",
	},nil
}

func TestPiSessionToConsolidationExecutorEndToEnd(t *testing.T) {
	ctx:=context.Background()
	root:=t.TempDir()
	sessionDir:=filepath.Join(root,"sessions")
	if err:=os.MkdirAll(sessionDir,0o700);err!=nil { t.Fatal(err) }
	header,_:=json.Marshal(map[string]any{
		"type":"session","version":3,"id":"pi-consolidation-session",
		"timestamp":"2026-12-10T08:00:00.000Z","cwd":"/tmp/hippora-project",
	})
	entry,_:=json.Marshal(map[string]any{
		"type":"message","id":"entry-1","parentId":nil,
		"timestamp":"2026-12-10T08:01:00.000Z",
		"message":map[string]any{"role":"user","content":"We decided the project stores durable memory in SQLite."},
	})
	fixture:=append(append(append([]byte{},header...),'\n'),entry...)
	fixture=append(fixture,'\n')
	if err:=os.WriteFile(filepath.Join(sessionDir,"pi-consolidation-session.jsonl"),fixture,0o600);err!=nil { t.Fatal(err) }

	dbPath:=filepath.Join(root,"hippora.db")
	store,err:=sqlitecore.Open(ctx,dbPath)
	if err!=nil { t.Fatal(err) }
	defer store.Close()
	checkpoints,err:=sqliteagent.OpenCheckpointStore(ctx,dbPath)
	if err!=nil { t.Fatal(err) }
	defer checkpoints.Close()

	policy,err:=project.NewWorkspaceMapped(map[string]string{"/tmp/hippora-project":"hippora-pi-consolidation"})
	if err!=nil { t.Fatal(err) }
	extracted:=core.MemoryCandidate{Type:"project_fact",Content:"HipporaMem stores durable project memory in SQLite.",Confidence:.97,Importance:.86}
	memoryService:=coreapp.NewMemoryService(store,nil)
	processor,err:=agentapp.NewMemoryEventProcessor(memoryService,piFixtureExtractor{candidates:[]core.MemoryCandidate{extracted}},policy)
	if err!=nil { t.Fatal(err) }
	piAdapter,err:=piadapter.New(piadapter.Options{SessionDir:sessionDir})
	if err!=nil { t.Fatal(err) }
	runtime,err:=agentruntime.New(piAdapter,checkpoints,processor)
	if err!=nil { t.Fatal(err) }
	synced,err:=runtime.SyncDiscoveredSessions(ctx)
	if err!=nil { t.Fatal(err) }
	if len(synced)!=1 || synced[0].Result.EventsProcessed!=1 { t.Fatalf("unexpected Pi sync result: %+v",synced) }

	scope:=core.Scope{Type:core.ScopeProject,ID:"hippora-pi-consolidation"}
	retrieval:=coreapp.NewRetrievalService(store)
	matcher,err:=coreretrieval.NewMatcher(retrieval)
	if err!=nil { t.Fatal(err) }
	executor:=coreapp.NewConsolidationExecutor(store,nil)
	service,err:=consolidationapp.NewService(matcher,piFlowAdjudicator{},executor,consolidationapp.Options{
		MatchLimit:5,MinConfidence:.7,Now:func()time.Time{return time.Now().UTC()},
	})
	if err!=nil { t.Fatal(err) }
	nextCandidate:=core.MemoryCandidate{
		Type:"project_fact",
		Content:"HipporaMem stores durable project memory in SQLite WAL mode.",
		Confidence:.98,Importance:.9,
	}
	result,err:=service.Consolidate(ctx,scope,nextCandidate,"pi-session-consolidation:session-1")
	if err!=nil { t.Fatalf("consolidate Pi-derived memory: %v",err) }
	if result.Execution.Status!=core.ConsolidationApplied { t.Fatalf("unexpected execution: %+v",result.Execution) }

	updated,err:=store.GetMemory(ctx,result.Execution.ResultMemoryID)
	if err!=nil { t.Fatal(err) }
	if updated.Content!="HipporaMem stores durable project memory in SQLite WAL mode." {
		t.Fatalf("Pi-to-Consolidation flow did not update canonical memory: %q",updated.Content)
	}
}
