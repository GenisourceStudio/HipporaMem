package companion

import (
	"fmt"

	"hippora/internal/core/domain"
	policycontract "hippora/internal/domainpolicy/contract"
)

var memoryTypes = map[string]bool{
	"user_preference":true,
	"personal_context":true,
	"relationship_context":true,
	"important_event":true,
	"experience":true,
	"goal":true,
}

type Policy struct{}

func New() *Policy { return &Policy{} }

func (p *Policy) Name() string { return "emotional_companion" }

func (p *Policy) ShouldProcess(event policycontract.EventContext) bool {
	// The initial companion policy only treats direct user messages as
	// authoritative personal input. Assistant-generated text and tool output
	// are not silently promoted into user facts.
	return event.EventType == "message.user"
}

func (p *Policy) ResolveScope(_ policycontract.EventContext) (domain.Scope,error) {
	scope:=domain.Scope{Type:domain.ScopePersonal}
	return scope,scope.Validate()
}

func (p *Policy) ExtractionGuidance() string {
	return `Extract only durable, explicitly user-stated personal context that may improve a respectful companion experience.
Allowed type values: user_preference, personal_context, relationship_context, important_event, experience, goal.
Use each exact snake_case type above; never invent a new type and do not use personal, fact, project_fact, or project_goal.
Do not infer personal attributes or turn a one-time emotion, temporary mood, rhetorical statement, or uncertain interpretation into a permanent fact.
Keep temporal context and uncertainty in the memory content when relevant.
Do not diagnose, moralize, or claim knowledge the user did not state.
Prefer a small number of high-confidence, user-correctable memories. Return no candidate for transient or low-value content.`
}

func (p *Policy) ValidateCandidate(candidate domain.MemoryCandidate) error {
	if err:=candidate.Validate();err!=nil { return err }
	if !memoryTypes[candidate.Type] {
		return fmt.Errorf("memory type %q is not allowed by Emotional Companion policy",candidate.Type)
	}
	return nil
}
