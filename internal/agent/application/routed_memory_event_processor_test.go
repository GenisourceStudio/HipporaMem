package application_test

import (
	"context"
	"fmt"
	"testing"

	"hippora/internal/agent/application"
	"hippora/internal/agent/contract"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/domainpolicy/builtin/companion"
	"hippora/internal/domainpolicy/builtin/project"
	"hippora/internal/domainpolicy/registry"
)

type routeAwareExtractor struct { calls int }
func (e *routeAwareExtractor) Extract(_ context.Context,request domain.MemoryExtractionRequest)([]domain.MemoryCandidate,error){
	e.calls++
	switch {
	case request.Content=="project source event":
		return []domain.MemoryCandidate{{Type:"project_fact",Content:"Project A runs on SQLite.",Confidence:0.96,Importance:0.8}},nil
	case request.Content=="personal source event":
		return []domain.MemoryCandidate{{Type:"user_preference",Content:"The user prefers short answers.",Confidence:0.95,Importance:0.7}},nil
	default:
		return nil,fmt.Errorf("unexpected source content %q",request.Content)
	}
}

func TestRoutedEventProcessorRoutesOneAgentToMultipleDomainPolicies(t *testing.T) {
	store:=openEventProcessorStore(t)
	projectPolicy,err:=project.NewWorkspaceMapped(map[string]string{"/workspace/project-a":"project-a"})
	if err!=nil { t.Fatal(err) }
	policies,err:=registry.New(projectPolicy,companion.New())
	if err!=nil { t.Fatal(err) }

	processor,err:=application.NewStaticRoutedMemoryEventProcessor(
		coreapp.NewMemoryService(store,nil),
		&routeAwareExtractor{},
		policies,
		[]registry.Route{
			{PolicyName:"project_development",AgentID:"pi",WorkspacePath:"/workspace/project-a"},
			{PolicyName:"emotional_companion",AgentID:"pi",SessionID:"personal-session"},
		},
	)
	if err!=nil { t.Fatalf("create routed processor: %v",err) }

	projectEvent:=contract.SessionEvent{
		EventID:"event-project",AgentID:"pi",SessionID:"project-session",
		EventType:"message.user",Actor:"user",Content:"project source event",
		Source:contract.SourceLocator{URI:"/sessions/project.jsonl",RecordID:"p1"},
		Metadata:map[string]string{"workspace_path":"/workspace/project-a","pi.entry_type":"message"},
	}
	personalEvent:=contract.SessionEvent{
		EventID:"event-personal",AgentID:"pi",SessionID:"personal-session",
		EventType:"message.user",Actor:"user",Content:"personal source event",
		Source:contract.SourceLocator{URI:"/sessions/personal.jsonl",RecordID:"u1"},
		Metadata:map[string]string{"pi.entry_type":"message"},
	}
	ctx:=context.Background()
	if err:=processor.Process(ctx,projectEvent);err!=nil { t.Fatalf("process project event: %v",err) }
	if err:=processor.Process(ctx,personalEvent);err!=nil { t.Fatalf("process personal event: %v",err) }

	projectResults,err:=store.SearchMemories(ctx,domain.MemorySearchRequest{
		Query:"SQLite",VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-a"}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	personalResults,err:=store.SearchMemories(ctx,domain.MemorySearchRequest{
		Query:"short answers",VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}},Limit:10,
	})
	if err!=nil { t.Fatal(err) }
	if len(projectResults)!=1 || projectResults[0].Type!="project_fact" {
		t.Fatalf("wrong Project route result: %+v",projectResults)
	}
	if len(personalResults)!=1 || personalResults[0].Type!="user_preference" {
		t.Fatalf("wrong Companion route result: %+v",personalResults)
	}
}

func TestRoutedEventProcessorFailsClosedForUnmappedSession(t *testing.T) {
	store:=openEventProcessorStore(t)
	projectPolicy,_:=project.New("project-a")
	policies,_:=registry.New(projectPolicy,companion.New())
	processor,err:=application.NewStaticRoutedMemoryEventProcessor(
		coreapp.NewMemoryService(store,nil),&routeAwareExtractor{},policies,
		[]registry.Route{{PolicyName:"project_development",AgentID:"pi",WorkspacePath:"/workspace/project-a"}},
	)
	if err!=nil { t.Fatal(err) }
	event:=contract.SessionEvent{
		EventID:"unmapped",AgentID:"pi",SessionID:"unknown",EventType:"message.user",Actor:"user",Content:"project source event",
		Source:contract.SourceLocator{URI:"/sessions/unknown.jsonl",RecordID:"u1"},
		Metadata:map[string]string{"workspace_path":"/workspace/unknown"},
	}
	if err:=processor.Process(context.Background(),event);err==nil {
		t.Fatal("unmapped session must fail closed instead of selecting a default policy")
	}
}
