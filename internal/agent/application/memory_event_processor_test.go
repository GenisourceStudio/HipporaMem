package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/agent/application"
	"hippora/internal/agent/contract"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/domainpolicy/builtin/companion"
	"hippora/internal/domainpolicy/builtin/project"
	policyregistry "hippora/internal/domainpolicy/registry"
)

type fakeMemoryExtractor struct {
	candidates []domain.MemoryCandidate
	err error
	calls int
	requests []domain.MemoryExtractionRequest
}

func (f *fakeMemoryExtractor) Extract(_ context.Context, request domain.MemoryExtractionRequest) ([]domain.MemoryCandidate,error) {
	f.calls++
	f.requests=append(f.requests,request)
	if f.err!=nil { return nil,f.err }
	return append([]domain.MemoryCandidate(nil),f.candidates...),nil
}

func openEventProcessorStore(t *testing.T) *sqlitecore.Store {
	t.Helper()
	store,err:=sqlitecore.Open(context.Background(),filepath.Join(t.TempDir(),"memory-event-processor.db"))
	if err!=nil { t.Fatalf("open Core store: %v",err) }
	t.Cleanup(func(){_ = store.Close()})
	return store
}

func newMemoryService(store *sqlitecore.Store) *coreapp.MemoryService {
	return coreapp.NewMemoryService(store,nil)
}

func testSessionEvent(eventID,eventType,actor,content string) contract.SessionEvent {
	return contract.SessionEvent{
		EventID:eventID,
		AgentID:"pi",
		SessionID:"session-processor-test",
		EventType:eventType,
		Actor:actor,
		Content:content,
		Source:contract.SourceLocator{
			URI:"/tmp/pi/sessions/session.jsonl",
			RecordID:"entry-"+eventID,
			Metadata:map[string]string{"agent":"pi"},
		},
		Metadata:map[string]string{"pi.entry_type":"message"},
	}
}

func TestMemoryEventProcessorAppliesProjectPolicyOnSharedCore(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"project_fact",Content:"The service uses SQLite WAL for local persistence.",Confidence:0.96,Importance:0.85,Tags:[]string{"storage"}},
		{Type:"decision",Content:"Keep Agent Adapters read-only.",Confidence:0.99,Importance:0.9},
	}}
	policy,err:=project.New("project-hippora")
	if err!=nil { t.Fatal(err) }
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,policy)
	if err!=nil { t.Fatal(err) }

	event:=testSessionEvent("event-project-1","message.user","user","We decided to keep the Agent Adapter read-only. Raw transcript should not be persisted.")
	if err:=processor.Process(context.Background(),event);err!=nil { t.Fatalf("process Project Development event: %v",err) }

	memories,err:=store.SearchMemories(context.Background(),domain.MemorySearchRequest{
		Query:"SQLite WAL",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-hippora"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(memories)!=1 || memories[0].Type!="project_fact" {
		t.Fatalf("expected one project_fact memory, got %+v",memories)
	}
	if memories[0].Scope!=(domain.Scope{Type:domain.ScopeProject,ID:"project-hippora"}) {
		t.Fatalf("wrong project scope: %+v",memories[0].Scope)
	}
	if memories[0].SourceRef!="/tmp/pi/sessions/session.jsonl#entry-event-project-1" {
		t.Fatalf("source locator was not retained: %q",memories[0].SourceRef)
	}
	if strings.Contains(memories[0].Content,"Raw transcript") {
		t.Fatal("raw session transcript leaked into extracted Memory")
	}
}

func TestMemoryEventProcessorAppliesCompanionPolicyOnSameCore(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"user_preference",Content:"The user prefers concise technical explanations.",Confidence:0.94,Importance:0.7},
	}}
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,companion.New())
	if err!=nil { t.Fatal(err) }

	event:=testSessionEvent("event-companion-1","message.user","user","Please keep future explanations concise.")
	if err:=processor.Process(context.Background(),event);err!=nil { t.Fatalf("process Companion event: %v",err) }
	memories,err:=store.SearchMemories(context.Background(),domain.MemorySearchRequest{
		Query:"concise technical explanations",VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(memories)!=1 { t.Fatalf("expected one personal memory, got %+v",memories) }
	if memories[0].Type!="user_preference" || memories[0].Scope.Type!=domain.ScopePersonal {
		t.Fatalf("wrong Companion memory: %+v",memories[0])
	}
}

func TestProjectAndCompanionPoliciesShareCoreWithoutSharingScope(t *testing.T) {
	store:=openEventProcessorStore(t)
	service:=newMemoryService(store)

	projectExtractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"decision",Content:"Adopt a clean Core Storage Port.",Confidence:0.98,Importance:0.8},
	}}
	projectPolicy,_:=project.New("project-a")
	projectProcessor,err:=application.NewMemoryEventProcessor(service,projectExtractor,projectPolicy)
	if err!=nil { t.Fatal(err) }

	companionExtractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"personal_context",Content:"The user is currently learning AI infrastructure.",Confidence:0.9,Importance:0.6},
	}}
	companionProcessor,err:=application.NewMemoryEventProcessor(service,companionExtractor,companion.New())
	if err!=nil { t.Fatal(err) }

	ctx:=context.Background()
	if err:=projectProcessor.Process(ctx,testSessionEvent("same-source-1","message.user","user","Project decision text"));err!=nil { t.Fatal(err) }
	if err:=companionProcessor.Process(ctx,testSessionEvent("same-source-2","message.user","user","Personal context text"));err!=nil { t.Fatal(err) }

	projectResults,err:=store.SearchMemories(ctx,domain.MemorySearchRequest{
		Query:"Core Storage Port",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-a"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	personalResults,err:=store.SearchMemories(ctx,domain.MemorySearchRequest{
		Query:"learning AI infrastructure",VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(projectResults)!=1 || len(personalResults)!=1 {
		t.Fatalf("policies did not produce isolated memories: project=%v personal=%v",len(projectResults),len(personalResults))
	}
	if projectResults[0].ID==personalResults[0].ID { t.Fatal("different domain policies unexpectedly created the same memory") }
}

func TestMemoryEventProcessorReplayIsIdempotent(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"project_fact",Content:"Project deploys with Docker Compose.",Confidence:0.92,Importance:0.7},
	}}
	policy,_:=project.New("project-replay")
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,policy)
	if err!=nil { t.Fatal(err) }
	event:=testSessionEvent("event-replay","message.user","user","We deploy with Docker Compose.")
	ctx:=context.Background()

	if err:=processor.Process(ctx,event);err!=nil { t.Fatalf("first processing: %v",err) }
	if err:=processor.Process(ctx,event);err!=nil { t.Fatalf("replayed processing: %v",err) }
	memories,err:=store.SearchMemories(ctx,domain.MemorySearchRequest{
		Query:"Docker Compose",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-replay"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(memories)!=1 { t.Fatalf("idempotent replay created %d memories, want 1",len(memories)) }
	if extractor.calls!=2 { t.Fatalf("extractor calls = %d, want replay-safe reprocessing count 2",extractor.calls) }
}

func TestCompanionPolicyDoesNotPromoteAssistantOutputToUserFact(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"user_preference",Content:"Assistant generated preference.",Confidence:0.99,Importance:0.9},
	}}
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,companion.New())
	if err!=nil { t.Fatal(err) }
	event:=testSessionEvent("assistant-event","message.assistant","assistant","Assistant response")
	if err:=processor.Process(context.Background(),event);err!=nil { t.Fatal(err) }
	if extractor.calls!=0 { t.Fatalf("Companion extractor called for assistant output %d times",extractor.calls) }
}

func TestMemoryEventProcessorRejectsPolicyTypeViolationAndExtractorFailure(t *testing.T) {
	store:=openEventProcessorStore(t)
	ctx:=context.Background()
	policy,_:=project.New("project-invalid")

	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"user_preference",Content:"This should not be accepted.",Confidence:0.9,Importance:0.5},
	}}
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,policy)
	if err!=nil { t.Fatal(err) }
	if err:=processor.Process(ctx,testSessionEvent("invalid-type","message.user","user","some text"));err==nil {
		t.Fatal("Project Policy should reject user_preference")
	}

	extractor.err=errors.New("model unavailable")
	if err:=processor.Process(ctx,testSessionEvent("extract-error","message.user","user","some other text"));err==nil {
		t.Fatal("extractor failure should be surfaced")
	}
}

func TestMemoryEventProcessorHonorsExplicitCandidateCeiling(t *testing.T) {
	store := openEventProcessorStore(t)
	policy, err := project.New("project-candidate-ceiling")
	if err != nil {
		t.Fatal(err)
	}
	candidates := make([]domain.MemoryCandidate, 3)
	for i := range candidates {
		candidates[i] = domain.MemoryCandidate{Type: "project_fact", Content: fmt.Sprintf("bounded candidate %d", i), Confidence: 0.9, Importance: 0.5}
	}
	extractor := &fakeMemoryExtractor{candidates: candidates}
	processor, err := application.NewMemoryEventProcessor(newMemoryService(store), extractor, policy)
	if err != nil {
		t.Fatal(err)
	}
	event := testSessionEvent("candidate-ceiling", "message.user", "user", "three explicit facts")
	if err := processor.WithMaxCandidates(2).Process(context.Background(), event); err == nil {
		t.Fatal("candidate count over the configured limit must be rejected")
	}
	memories, err := store.ListMemoriesForVectorIndex(context.Background(), "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(memories) != 0 {
		t.Fatalf("rejected candidate batch wrote %d Memories", len(memories))
	}
	if err := processor.WithMaxCandidates(3).Process(context.Background(), event); err != nil {
		t.Fatalf("same event should be accepted within the configured ceiling: %v", err)
	}
	memories, err = store.ListMemoriesForVectorIndex(context.Background(), "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(memories) != 3 {
		t.Fatalf("accepted candidate batch wrote %d Memories, want 3", len(memories))
	}
}

func TestMemoryEventProcessorCanonicalizesCandidateOrderOnReplay(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"project_fact",Content:"Zulu fact",Confidence:0.8,Importance:0.6},
		{Type:"project_fact",Content:"Alpha fact",Confidence:0.9,Importance:0.7},
	}}
	policy,_:=project.New("project-stable-order")
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,policy)
	if err!=nil { t.Fatal(err) }
	event:=testSessionEvent("event-stable-order","message.user","user","two durable facts")

	if err:=processor.Process(context.Background(),event);err!=nil { t.Fatalf("first processing: %v",err) }
	extractor.candidates=[]domain.MemoryCandidate{
		{Type:"project_fact",Content:"  Alpha fact  ",Confidence:0.9,Importance:0.7},
		{Type:"project_fact",Content:"Bravo fact",Confidence:0.85,Importance:0.65},
		{Type:"project_fact",Content:"Zulu fact",Confidence:0.8,Importance:0.6},
	}
	if err:=processor.Process(context.Background(),event);err!=nil {
		t.Fatalf("replay with reordered but equivalent candidates: %v",err)
	}
	memories,err:=store.SearchMemories(context.Background(),domain.MemorySearchRequest{
		Query:"Alpha",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-stable-order"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(memories)!=1 { t.Fatalf("reordered replay created duplicate Alpha memories: %+v",memories) }
	zulu,err:=store.SearchMemories(context.Background(),domain.MemorySearchRequest{
		Query:"Zulu",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-stable-order"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(zulu)!=1 { t.Fatalf("candidate position change created duplicate Zulu memories: %+v",zulu) }
	bravo,err:=store.SearchMemories(context.Background(),domain.MemorySearchRequest{
		Query:"Bravo",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-stable-order"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(bravo)!=1 { t.Fatalf("new candidate was not persisted after replay: %+v",bravo) }
}

func TestWorkspacePathIsUsedForScopeButNotSentToExtractorOrPersisted(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{candidates:[]domain.MemoryCandidate{
		{Type:"project_fact",Content:"The project uses an explicit workspace mapping.",Confidence:0.95,Importance:0.7},
	}}
	policy,err:=project.NewWorkspaceMapped(map[string]string{"/Users/private/project":"project-private"})
	if err!=nil { t.Fatal(err) }
	processor,err:=application.NewMemoryEventProcessor(newMemoryService(store),extractor,policy)
	if err!=nil { t.Fatal(err) }

	event:=testSessionEvent("event-private-path","message.user","user","The workspace is configured.")
	event.Metadata["workspace_path"]="/Users/private/project"
	if err:=processor.Process(context.Background(),event);err!=nil { t.Fatal(err) }
	if len(extractor.requests)!=1 { t.Fatalf("extractor requests = %d, want 1",len(extractor.requests)) }
	if extractor.requests[0].Metadata["workspace_path"]!="" {
		t.Fatalf("local workspace path was sent to extractor: %+v",extractor.requests[0].Metadata)
	}
	memories,err:=store.SearchMemories(context.Background(),domain.MemorySearchRequest{
		Query:"explicit workspace mapping",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-private"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(memories)!=1 { t.Fatalf("memories = %+v, want one",memories) }
	if strings.Contains(memories[0].SourceRef,"/Users/private/project") {
		t.Fatalf("local workspace path leaked into SourceRef: %q",memories[0].SourceRef)
	}
	for key,value:=range memories[0].Metadata {
		if strings.Contains(key,"path") || strings.Contains(value,"/Users/private/project") {
			t.Fatalf("local workspace path leaked into Memory Metadata: %+v",memories[0].Metadata)
		}
	}
}

func TestRegisteredProcessorRejectsUnknownPolicy(t *testing.T) {
	store:=openEventProcessorStore(t)
	extractor:=&fakeMemoryExtractor{}
	registeredPolicy,_:=project.New("project-a")
	registry,err:=policyregistry.New(registeredPolicy)
	if err!=nil { t.Fatal(err) }
	_,err=application.NewRegisteredMemoryEventProcessor(newMemoryService(store),extractor,registry,"not-registered")
	if err==nil { t.Fatal("unknown policy must fail processor construction") }
}
