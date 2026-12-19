package authorization

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

func TestGuardAppliesSamePolicyAcrossEntryPoints(t *testing.T) {
	guard := NewGuard(New("agent-a", "agent-b"))
	projectCaller := Scope{Type: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-1"}
	projectTarget := Scope{Type: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-1"}
	personalTarget := Scope{Type: domain.ScopePersonal, AgentID: "agent-a"}
	privateTarget := Scope{Type: domain.ScopeAgentPrivate, AgentID: "agent-a"}

	tests := []struct {
		name   string
		op     Operation
		caller Scope
		target Scope
		allow  bool
	}{
		{"project read", OpRead, projectCaller, projectTarget, true},
		{"project write", OpWrite, projectCaller, projectTarget, true},
		{"project wrong project", OpRead, projectCaller, Scope{Type: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-2"}, false},
		{"project missing caller project", OpRead, Scope{Type: domain.ScopeProject, AgentID: "agent-a"}, projectTarget, false},
		{"private read same agent", OpRead, Scope{Type: domain.ScopeAgentPrivate, AgentID: "agent-a"}, privateTarget, true},
		{"private read other agent", OpRead, Scope{Type: domain.ScopeAgentPrivate, AgentID: "agent-b"}, privateTarget, false},
		{"private target with project", OpRead, projectCaller, Scope{Type: domain.ScopeAgentPrivate, AgentID: "agent-a", ProjectID: "project-1"}, false},
		{"personal read other agent", OpRead, Scope{Type: domain.ScopePersonal, AgentID: "agent-b"}, personalTarget, true},
		{"personal write other agent", OpWrite, Scope{Type: domain.ScopePersonal, AgentID: "agent-b"}, personalTarget, false},
		{"personal write owner", OpWrite, Scope{Type: domain.ScopePersonal, AgentID: "agent-a"}, personalTarget, true},
		{"missing caller type", OpRead, Scope{AgentID: "agent-a", ProjectID: "project-1"}, projectTarget, false},
		{"missing caller agent", OpRead, Scope{Type: domain.ScopeProject, ProjectID: "project-1"}, projectTarget, false},
		{"unregistered caller", OpRead, Scope{Type: domain.ScopeProject, AgentID: "agent-z", ProjectID: "project-1"}, projectTarget, false},
		{"missing target type", OpRead, projectCaller, Scope{AgentID: "agent-a", ProjectID: "project-1"}, false},
	}

	entries := []EntryPoint{EntryAPI, EntryMCP, EntryRetrieval}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, entry := range entries {
				err := guard.Check(context.Background(), entry, test.op, test.caller, test.target)
				if test.allow && err != nil {
					t.Fatalf("%s denied allowed request: %v", entry, err)
				}
				if !test.allow {
					if err == nil {
						t.Fatalf("%s allowed denied request", entry)
					}
					if !IsDenied(err) {
						t.Fatalf("%s returned non-denial error: %v", entry, err)
					}
				}
			}
		})
	}
}

func TestGuardDeniesUnknownEntryPointAndOperation(t *testing.T) {
	guard := NewGuard(New())
	scope := Scope{Type: domain.ScopePersonal, AgentID: "agent-a"}
	if err := guard.Check(context.Background(), "unknown", OpRead, scope, scope); !IsDenied(err) {
		t.Fatalf("unknown entry point should be denied: %v", err)
	}
	if err := guard.Check(context.Background(), EntryAPI, "export", scope, scope); !IsDenied(err) {
		t.Fatalf("unknown operation should be denied: %v", err)
	}
}

func TestLegacyInferenceIsOptIn(t *testing.T) {
	strict := NewGuard(New())
	target := Scope{Type: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-1"}
	caller := Scope{AgentID: "agent-a", ProjectID: "project-1"}
	if err := strict.Check(context.Background(), EntryAPI, OpRead, caller, target); err == nil {
		t.Fatal("strict authorizer must deny missing caller type")
	}
	legacy := NewGuard(&Authorizer{LegacyInference: true})
	if err := legacy.Check(context.Background(), EntryAPI, OpRead, caller, target); err != nil {
		t.Fatalf("legacy inference should allow matching project: %v", err)
	}
}

func TestKnownAgentsRestrictBothSides(t *testing.T) {
	authorizer := New("agent-a")
	scope := Scope{Type: domain.ScopePersonal, AgentID: "agent-b"}
	if err := authorizer.Authorize(context.Background(), OpRead, scope, scope); !IsDenied(err) {
		t.Fatalf("unregistered target should be denied: %v", err)
	}
}
