package project

import (
	"errors"
	"fmt"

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

type Policy struct { projectID string }

func New(projectID string) (*Policy,error) {
	if projectID == "" { return nil,errors.New("Project Development policy requires a project ID") }
	return &Policy{projectID:projectID},nil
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

func (p *Policy) ResolveScope(_ policycontract.EventContext) (domain.Scope,error) {
	if p == nil || p.projectID == "" { return domain.Scope{},errors.New("Project Development policy is not configured") }
	scope:=domain.Scope{Type:domain.ScopeProject,ID:p.projectID}
	return scope,scope.Validate()
}

func (p *Policy) ExtractionGuidance() string {
	return `Extract durable project-development knowledge only.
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
