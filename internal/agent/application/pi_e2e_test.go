package application_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/adapters/sqliteagent"
	"hippora/internal/adapters/sqlitecore"
	piadapter "hippora/internal/agent/adapters/pi"
	agentapplication "hippora/internal/agent/application"
	"hippora/internal/agent/contract"
	agentruntime "hippora/internal/agent/runtime"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/domainpolicy/builtin/companion"
	"hippora/internal/domainpolicy/builtin/project"
	policycontract "hippora/internal/domainpolicy/contract"
	policyregistry "hippora/internal/domainpolicy/registry"
)

func TestPiSessionToCoreMemoryEndToEndForBothDomainPolicies(t *testing.T) {
	tests:=[]struct{
		name string
		sessionID string
		rawText string
		policy policycontract.Policy
		candidate domain.MemoryCandidate
		expectedScope domain.Scope
		searchQuery string
	}{
		{
			name:"project-development",
			sessionID:"pi-project-session",
			rawText:"We discussed an implementation detail in the coding session.",
			policy:mustMappedProjectPolicy(t,map[string]string{"/tmp/hippora-project":"project-pi-e2e"}),
			candidate:domain.MemoryCandidate{Type:"project_fact",Content:"The project uses a dedicated Core SQLite adapter.",Confidence:0.97,Importance:0.86},
			expectedScope:domain.Scope{Type:domain.ScopeProject,ID:"project-pi-e2e"},
			searchQuery:"dedicated Core SQLite adapter",
		},
		{
			name:"emotional-companion",
			sessionID:"pi-companion-session",
			rawText:"I would like explanations to be calm and concise.",
			policy:companion.New(),
			candidate:domain.MemoryCandidate{Type:"user_preference",Content:"The user prefers calm, concise explanations.",Confidence:0.95,Importance:0.74},
			expectedScope:domain.Scope{Type:domain.ScopePersonal},
			searchQuery:"calm concise explanations",
		},
	}

	for _,test:=range tests {
		t.Run(test.name,func(t *testing.T){
			ctx:=context.Background()
			root:=t.TempDir()
			sessionDir:=filepath.Join(root,"sessions")
			if err:=os.MkdirAll(sessionDir,0o700);err!=nil { t.Fatal(err) }
			sessionPath:=filepath.Join(sessionDir,test.sessionID+".jsonl")
			header,_:=json.Marshal(map[string]any{
				"type":"session","version":3,"id":test.sessionID,
				"timestamp":"2026-12-10T08:00:00.000Z","cwd":"/tmp/hippora-project",
			})
			entry,_:=json.Marshal(map[string]any{
				"type":"message","id":"entry-1","parentId":nil,
				"timestamp":"2026-12-10T08:01:00.000Z",
				"message":map[string]any{"role":"user","content":test.rawText},
			})
			fixture:=append(append(append([]byte{},header...), '\n'), entry...)
			fixture=append(fixture,'\n')
			if err:=os.WriteFile(sessionPath,fixture,0o600);err!=nil { t.Fatal(err) }
			before,err:=os.ReadFile(sessionPath)
			if err!=nil { t.Fatal(err) }

			dbPath:=filepath.Join(root,"hippora.db")
			store,err:=sqlitecore.Open(ctx,dbPath)
			if err!=nil { t.Fatalf("open Core SQLite: %v",err) }
			defer store.Close()
			checkpoints,err:=sqliteagent.OpenCheckpointStore(ctx,dbPath)
			if err!=nil { t.Fatalf("open Agent Checkpoint Store: %v",err) }
			defer checkpoints.Close()

			piAdapter,err:=piadapter.New(piadapter.Options{SessionDir:sessionDir})
			if err!=nil { t.Fatalf("new Pi Adapter: %v",err) }
			extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{test.candidate}}
			memoryService:=coreapp.NewMemoryService(store,nil)
			registry,err:=policyregistry.New(test.policy)
			if err!=nil { t.Fatalf("create static Domain Policy Registry: %v",err) }
			eventProcessor,err:=agentapplication.NewRegisteredMemoryEventProcessor(memoryService,extractor,registry,test.policy.Name())
			if err!=nil { t.Fatalf("create Agent Event Processor from registry: %v",err) }
			runtime,err:=agentruntime.New(piAdapter,checkpoints,eventProcessor)
			if err!=nil { t.Fatalf("create Agent Runtime: %v",err) }

			first,err:=runtime.SyncDiscoveredSessions(ctx)
			if err!=nil { t.Fatalf("sync Pi session: %v",err) }
			if len(first)!=1 || first[0].Result.EventsProcessed!=1 {
				t.Fatalf("unexpected first sync result: %+v",first)
			}
			if first[0].Result.Checkpoint.Value=="" { t.Fatal("Pi checkpoint cursor was not advanced") }

			memories,err:=store.SearchMemories(ctx,domain.MemorySearchRequest{
				Query:test.searchQuery,VisibleScopes:[]domain.Scope{test.expectedScope},Limit:10,
			})
			if err!=nil { t.Fatalf("retrieve Core memory: %v",err) }
			if len(memories)!=1 { t.Fatalf("memory retrieval results = %d, want 1: %+v",len(memories),memories) }
			memory:=memories[0]
			if memory.Scope!=test.expectedScope || memory.Type!=test.candidate.Type {
				t.Fatalf("memory has wrong domain scope/type: %+v",memory)
			}
			if memory.Content==test.rawText || strings.Contains(memory.Content,"coding session") {
				t.Fatalf("raw session text was persisted instead of extracted candidate: %q",memory.Content)
			}
			if memory.Metadata["domain_policy"]!=test.policy.Name() {
				t.Fatalf("memory policy metadata = %q, want %q",memory.Metadata["domain_policy"],test.policy.Name())
			}
			if strings.Contains(memory.SourceRef,sessionDir) || strings.Contains(memory.SourceRef,root) {
				t.Fatalf("local session path leaked into persisted SourceRef: %q",memory.SourceRef)
			}
			if !strings.HasPrefix(memory.SourceRef,"agent://pi/session/") {
				t.Fatalf("expected opaque Pi source URI, got %q",memory.SourceRef)
			}

			replay,err:=runtime.SyncDiscoveredSessions(ctx)
			if err!=nil { t.Fatalf("sync already-checkpointed Pi session: %v",err) }
			if len(replay)!=1 || replay[0].Result.RecordsRead!=0 || replay[0].Result.EventsProcessed!=0 {
				t.Fatalf("already-checkpointed session should have no new events: %+v",replay)
			}
			if extractor.calls!=1 { t.Fatalf("extractor called %d times, want 1 after checkpointed replay",extractor.calls) }

			after,err:=os.ReadFile(sessionPath)
			if err!=nil { t.Fatal(err) }
			if string(before)!=string(after) { t.Fatal("end-to-end Pi sync modified the source session file") }
		})
	}
}

func mustMappedProjectPolicy(t *testing.T,mapping map[string]string) *project.Policy {
	t.Helper()
	policy,err:=project.NewWorkspaceMapped(mapping)
	if err!=nil { t.Fatal(err) }
	return policy
}

var _ contract.EventProcessor = (*agentapplication.MemoryEventProcessor)(nil)
