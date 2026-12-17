package project

import (
	"strings"
	"testing"

	"hippora/internal/core/domain"
	policycontract "hippora/internal/domainpolicy/contract"
)

func TestWorkspaceMappingResolvesProjectScope(t *testing.T) {
	policy,err:=NewWorkspaceMapped(map[string]string{
		"/workspace/hippora/":"project-hippora",
	})
	if err!=nil { t.Fatal(err) }
	scope,err:=policy.ResolveScope(policycontract.EventContext{
		Metadata:map[string]string{"workspace_path":"/workspace/hippora"},
	})
	if err!=nil { t.Fatal(err) }
	expected:=domain.Scope{Type:domain.ScopeProject,ID:"project-hippora"}
	if scope!=expected { t.Fatalf("scope = %+v, want %+v",scope,expected) }
}

func TestWorkspaceMappingRejectsUnknownOrRelativeWorkspace(t *testing.T) {
	policy,err:=NewWorkspaceMapped(map[string]string{"/workspace/known":"project-known"})
	if err!=nil { t.Fatal(err) }
	_,err=policy.ResolveScope(policycontract.EventContext{Metadata:map[string]string{"workspace_path":"/workspace/unknown"}})
	if err==nil { t.Fatal("unknown workspace should not be assigned to a project") }
	if _,err:=NewWorkspaceMapped(map[string]string{"relative/path":"project"});err==nil {
		t.Fatal("relative workspace mapping should be rejected")
	}
}

func TestProjectPolicyRejectsUnrecognizedMemoryTypes(t *testing.T) {
	policy,err:=New("project-a")
	if err!=nil { t.Fatal(err) }
	if err:=policy.ValidateCandidate(domain.MemoryCandidate{
		Type:"personal_context",Content:"private detail",Confidence:0.9,Importance:0.7,
	});err==nil {
		t.Fatal("Project Development policy must reject Companion memory types")
	}
}

func TestProjectPolicyNamesExactAllowedTypesForProvider(t *testing.T) {
	policy,err:=New("project-a")
	if err!=nil { t.Fatal(err) }
	guidance:=policy.ExtractionGuidance()
	if !strings.Contains(guidance,"Allowed type values: project_fact, decision, constraint, task, progress, bug, lesson_learned.") {
		t.Fatalf("Project Development guidance lacks the complete allowed type list: %s",guidance)
	}
}
