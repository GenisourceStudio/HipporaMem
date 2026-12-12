package registry

import (
	"strings"
	"testing"

	policycontract "hippora/internal/domainpolicy/contract"
	"hippora/internal/domainpolicy/builtin/companion"
	"hippora/internal/domainpolicy/builtin/project"
)

func TestRouterUsesMostSpecificStaticRoute(t *testing.T) {
	projectPolicy,err:=project.New("project-a")
	if err!=nil { t.Fatal(err) }
	registry,err:=New(projectPolicy,companion.New())
	if err!=nil { t.Fatal(err) }
	router,err:=NewRouter(registry,[]Route{
		{PolicyName:"project_development",AgentID:"pi"},
		{PolicyName:"emotional_companion",AgentID:"pi",SessionID:"personal-session"},
	})
	if err!=nil { t.Fatal(err) }

	projectResolved,err:=router.Resolve(policycontract.EventContext{AgentID:"pi",SessionID:"project-session"})
	if err!=nil { t.Fatal(err) }
	if projectResolved.Name()!="project_development" { t.Fatalf("policy = %q, want project_development",projectResolved.Name()) }

	companionResolved,err:=router.Resolve(policycontract.EventContext{AgentID:"pi",SessionID:"personal-session"})
	if err!=nil { t.Fatal(err) }
	if companionResolved.Name()!="emotional_companion" { t.Fatalf("policy = %q, want emotional_companion",companionResolved.Name()) }
}

func TestRouterResolvesWorkspaceAndFailsClosedForUnknownWorkspace(t *testing.T) {
	projectPolicy,err:=project.New("unused")
	if err!=nil { t.Fatal(err) }
	registry,err:=New(projectPolicy)
	if err!=nil { t.Fatal(err) }
	router,err:=NewRouter(registry,[]Route{
		{PolicyName:"project_development",AgentID:"pi",WorkspacePath:"/workspace/project-a"},
	})
	if err!=nil { t.Fatal(err) }

	resolved,err:=router.Resolve(policycontract.EventContext{
		AgentID:"pi",SessionID:"session-a",Metadata:map[string]string{"workspace_path":"/workspace/project-a/"},
	})
	if err!=nil { t.Fatal(err) }
	if resolved.Name()!="project_development" { t.Fatalf("policy = %q",resolved.Name()) }

	_,err=router.Resolve(policycontract.EventContext{
		AgentID:"pi",SessionID:"session-b",Metadata:map[string]string{"workspace_path":"/workspace/unknown"},
	})
	if err==nil { t.Fatal("unknown workspace must not fall through to an unrelated policy") }
}

func TestRouterRejectsAmbiguousRoutes(t *testing.T) {
	registry,err:=New(companion.New())
	if err!=nil { t.Fatal(err) }
	// Same matching specificity but different policies is never resolved by order.
	other,err:=project.New("project-a")
	if err!=nil { t.Fatal(err) }
	registry,err=New(companion.New(),other)
	if err!=nil { t.Fatal(err) }
	router,err:=NewRouter(registry,[]Route{
		{PolicyName:"emotional_companion",AgentID:"pi",SessionID:"session-a"},
		{PolicyName:"project_development",AgentID:"pi",SessionID:"session-b"},
	})
	if err!=nil { t.Fatal(err) }
	_,err=router.Resolve(policycontract.EventContext{AgentID:"pi",SessionID:"session-a"})
	if err!=nil { t.Fatal(err) }
	_,err=router.Resolve(policycontract.EventContext{AgentID:"pi",SessionID:"session-b"})
	if err!=nil { t.Fatal(err) }

	ambiguous,err:=NewRouter(registry,[]Route{
		{PolicyName:"emotional_companion",AgentID:"pi"},
		{PolicyName:"project_development",AgentID:"pi"},
	})
	if err!=nil { t.Fatal(err) }
	_,err=ambiguous.Resolve(policycontract.EventContext{AgentID:"pi",SessionID:"session-a"})
	if err==nil || !strings.Contains(err.Error(),"ambiguous") { t.Fatalf("ambiguous route error = %v",err) }
}

func TestRouterRejectsInvalidOrUnknownRoutes(t *testing.T) {
	registry,err:=New(companion.New())
	if err!=nil { t.Fatal(err) }
	cases:=[]Route{
		{PolicyName:"emotional_companion"},
		{PolicyName:"not-registered",AgentID:"pi"},
		{PolicyName:"emotional_companion",WorkspacePath:"relative/path"},
	}
	for _,route:=range cases {
		if _,err:=NewRouter(registry,[]Route{route});err==nil { t.Errorf("invalid route accepted: %+v",route) }
	}
}

func TestRouterAllowsOverlappingRoutesToSamePolicy(t *testing.T) {
	policy,err:=project.New("project-a")
	if err!=nil { t.Fatal(err) }
	policies,err:=New(policy)
	if err!=nil { t.Fatal(err) }
	router,err:=NewRouter(policies,[]Route{
		{PolicyName:"project_development",AgentID:"pi"},
		{PolicyName:"project_development",WorkspacePath:"/workspace/project-a"},
	})
	if err!=nil { t.Fatal(err) }
	resolved,err:=router.Resolve(policycontract.EventContext{
		AgentID:"pi",
		Metadata:map[string]string{"workspace_path":"/workspace/project-a"},
	})
	if err!=nil { t.Fatalf("same-policy overlap should be safe: %v",err) }
	if resolved.Name()!="project_development" { t.Fatalf("resolved policy = %q",resolved.Name()) }
}
