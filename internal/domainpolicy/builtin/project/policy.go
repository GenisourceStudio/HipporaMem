package project

import (
	"errors"
	"fmt"
	"path/filepath"

	"hippora/internal/core/domain"
	policycontract "hippora/internal/domainpolicy/contract"
)

var memoryTypes = map[string]bool{
	"project_fact":true,
	"decision":true,
	"constraint":true,
	"task":true,
	"progress":true,
	"bug":true,
	"lesson_learned":true,
}

type Policy struct {
	projectID string
	workspaceProjects map[string]string
}

func New(projectID string) (*Policy,error) {
	if projectID == "" { return nil,errors.New("Project Development policy requires a project ID") }
	return &Policy{projectID:projectID},nil
}

// NewWorkspaceMapped resolves project scope from normalized session metadata.
// Keys are canonical workspace paths supplied by the Agent Adapter.
func NewWorkspaceMapped(workspaceProjects map[string]string) (*Policy,error) {
	if len(workspaceProjects)==0 { return nil,errors.New("workspace-to-project mapping must not be empty") }
	mapping:=make(map[string]string,len(workspaceProjects))
	for workspace,projectID:=range workspaceProjects {
		if workspace=="" || projectID=="" { return nil,errors.New("workspace paths and project IDs must not be empty") }
		if !filepath.IsAbs(workspace) { return nil,fmt.Errorf("workspace path %q must be absolute",workspace) }
		mapping[filepath.Clean(workspace)]=projectID
	}
	return &Policy{workspaceProjects:mapping},nil
}

func (p *Policy) Name() string { return "project_development" }

func (p *Policy) ShouldProcess(event policycontract.EventContext) bool {
	switch event.EventType {
	case "message.user","message.assistant","tool.result","session.compaction","session.branch_summary","session.custom_message":
		return true
	default:
		return false
	}
}

func (p *Policy) ResolveScope(event policycontract.EventContext) (domain.Scope,error) {
	if p==nil { return domain.Scope{},errors.New("Project Development policy is not configured") }
	projectID:=p.projectID
	if projectID=="" {
		workspace:=filepath.Clean(event.Metadata["workspace_path"])
		mapped,ok:=p.workspaceProjects[workspace]
		if !ok { return domain.Scope{},fmt.Errorf("no project is mapped for workspace %q",workspace) }
		projectID=mapped
	}
	scope:=domain.Scope{Type:domain.ScopeProject,ID:projectID}
	return scope,scope.Validate()
}

func (p *Policy) ExtractionGuidance() string {
	return `Extract durable project-development knowledge only.
Allowed type values: project_fact, decision, constraint, task, progress, bug, lesson_learned.
Use each exact snake_case type above; never invent a new type and do not use project, project_goal, fact, event, or user_preference.
Capture explicit project facts, architecture and implementation decisions, constraints, tasks, progress, bugs, and lessons learned.
Preserve technical names, versions, dates, ownership, and dependencies when explicitly present.
Do not turn transient debugging noise, speculative suggestions, or unaccepted proposals into confirmed project facts.
Prefer concise, self-contained memories that will help a future coding agent continue the project.
Return no candidate when the event contains no durable project knowledge.`
}

func (p *Policy) ValidateCandidate(candidate domain.MemoryCandidate) error {
	if err:=candidate.Validate();err!=nil { return err }
	if !memoryTypes[candidate.Type] {
		return fmt.Errorf("memory type %q is not allowed by Project Development policy",candidate.Type)
	}
	return nil
}
