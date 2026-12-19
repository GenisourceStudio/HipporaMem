package coreadapter

import (
	"context"
	"testing"

	authz "hippora/internal/agent/adapters/authorization"
	coredomain "hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

func TestGuardAdapterConsistentAcrossCoreEntryPoints(t *testing.T) {
	ctx := context.Background()
	guard := authz.NewGuard(authz.New("agent-a", "agent-b"))
	principal := httpapi.Principal{Subject: "agent-a", ReadableScopes: []coredomain.Scope{{Type: coredomain.ScopeProject, ID: "project-1"}},
		WritableScopes: []coredomain.Scope{{Type: coredomain.ScopeProject, ID: "project-1"}}}
	project := coredomain.Scope{Type: coredomain.ScopeProject, ID: "project-1"}
	other := coredomain.Scope{Type: coredomain.ScopeProject, ID: "project-2"}

	for _, entry := range []authz.EntryPoint{authz.EntryAPI, authz.EntryMCP, authz.EntryRetrieval} {
		if err := Authorize(ctx, guard, entry, authz.OpRead, principal, project); err != nil {
			t.Fatalf("%s read own project denied: %v", entry, err)
		}
		if err := Authorize(ctx, guard, entry, authz.OpRead, principal, other); !authz.IsDenied(err) {
			t.Fatalf("%s read other project = %v", entry, err)
		}
	}
}

func TestGuardAdapterNilGuardAndCallerMapping(t *testing.T) {
	if err := Authorize(context.Background(), nil, authz.EntryAPI, authz.OpRead, httpapi.Principal{}, coredomain.Scope{Type: coredomain.ScopePersonal}); err != nil {
		t.Fatalf("optional nil guard must be a no-op: %v", err)
	}
	p := httpapi.Principal{Subject: "agent-a", ReadableScopes: []coredomain.Scope{{Type: coredomain.ScopeProject, ID: "p1"}}}
	caller := PrincipalToCaller(p)
	if caller.AgentID != "agent-a" || caller.Type != "project" || caller.ProjectID != "p1" {
		t.Fatalf("caller = %+v", caller)
	}
	target := CoreScopeToTarget(coredomain.Scope{Type: coredomain.ScopeAgentPrivate, ID: "agent-a"}, "agent-a")
	if target.Type != "agent_private" || target.AgentID != "agent-a" || target.ProjectID != "" {
		t.Fatalf("target = %+v", target)
	}
}

func TestHTTPGuardFactoryMatchesGuardDecision(t *testing.T) {
	guard := authz.NewGuard(authz.New("agent-a"))
	fn := HTTPGuard(guard)
	ctx := context.Background()
	principal := httpapi.Principal{Subject: "agent-a", ReadableScopes: []coredomain.Scope{{Type: coredomain.ScopeProject, ID: "project-1"}}}
	if err := fn(ctx, "api", "read", principal, coredomain.Scope{Type: coredomain.ScopeProject, ID: "project-1"}); err != nil {
		t.Fatalf("own scope read denied: %v", err)
	}
	if err := fn(ctx, "api", "read", principal, coredomain.Scope{Type: coredomain.ScopeProject, ID: "project-2"}); err == nil {
		t.Fatal("cross-project read must be denied")
	}
}
