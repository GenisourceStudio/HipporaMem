// Package application contains the integration use cases between the
// Agent Runtime and the generic Core Application API.
package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"encoding/json"
	"strings"

	"hippora/internal/agent/contract"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	policycontract "hippora/internal/domainpolicy/contract"
	policyregistry "hippora/internal/domainpolicy/registry"
)

type MemoryEventProcessor struct {
	memories *coreapp.MemoryService
	extractor ports.MemoryExtractor
	policy policycontract.Policy
	maxCandidates int
}

func NewMemoryEventProcessor(
	memories *coreapp.MemoryService,
	extractor ports.MemoryExtractor,
	policy policycontract.Policy,
) (*MemoryEventProcessor,error) {
	if memories==nil { return nil,errors.New("Core Memory Service is required") }
	if extractor==nil { return nil,errors.New("Memory Extractor is required") }
	if policy==nil { return nil,errors.New("Domain Policy is required") }
	return &MemoryEventProcessor{
		memories:memories,extractor:extractor,policy:policy,maxCandidates:20,
	},nil
}


func NewRegisteredMemoryEventProcessor(
	memories *coreapp.MemoryService,
	extractor ports.MemoryExtractor,
	registry *policyregistry.Registry,
	policyName string,
) (*MemoryEventProcessor,error) {
	if registry==nil { return nil,errors.New("Domain Policy Registry is required") }
	policy,err:=registry.Get(policyName)
	if err!=nil { return nil,err }
	return NewMemoryEventProcessor(memories,extractor,policy)
}

func (p *MemoryEventProcessor) WithMaxCandidates(limit int) *MemoryEventProcessor {
	if limit>0 { p.maxCandidates=limit }
	return p
}

// Process transforms one in-memory Unified Session Event into zero or more
// durable Memory records. Candidate writes are individually idempotent so an
// event replay after a partial failure does not duplicate already-written
// memories. Raw event content is passed to the extractor but is not persisted.
func (p *MemoryEventProcessor) Process(ctx context.Context,event contract.SessionEvent) error {
	_,err:=p.ProcessCount(ctx,event)
	return err
}

// ProcessCount behaves like Process and additionally returns the number of
// durable Memories created for the event (idempotent replays return 0).
func (p *MemoryEventProcessor) ProcessCount(ctx context.Context,event contract.SessionEvent) (int,error) {
	if p==nil || p.memories==nil || p.extractor==nil || p.policy==nil {
		return 0,errors.New("Agent Memory Event Processor is not configured")
	}
	if event.EventID=="" || event.AgentID=="" || event.SessionID=="" || event.EventType=="" || event.Source.RecordID=="" {
		return 0,errors.New("Unified Session Event is missing stable identity or source locator")
	}
	if !p.policy.ShouldProcess(toPolicyContext(event)) { return 0,nil }
	if strings.TrimSpace(event.Content)=="" { return 0,nil }

	contextValue:=toPolicyContext(event)
	scope,err:=p.policy.ResolveScope(contextValue)
	if err!=nil { return 0,fmt.Errorf("resolve %s Domain Policy scope: %w",p.policy.Name(),err) }
	if err:=scope.Validate();err!=nil { return 0,fmt.Errorf("Domain Policy returned invalid scope: %w",err) }

	candidates,err:=p.extractor.Extract(ctx,domain.MemoryExtractionRequest{
		Instruction:p.policy.ExtractionGuidance(),
		EventType:event.EventType,
		Actor:event.Actor,
		Content:event.Content,
		Metadata:safeExtractionMetadata(event.Metadata),
	})
	if err!=nil { return 0,fmt.Errorf("extract memory candidates using %s policy: %w",p.policy.Name(),err) }
	if len(candidates)>p.maxCandidates {
		return 0,fmt.Errorf("extractor returned %d candidates; maximum is %d",len(candidates),p.maxCandidates)
	}

	candidates=stableCandidates(candidates)
	created:=0
	sourceRef:=event.Source.URI
	if sourceRef!="" { sourceRef+="#" }
	sourceRef+=event.Source.RecordID

	for index,candidate:=range candidates {
		if err:=p.policy.ValidateCandidate(candidate);err!=nil {
			return 0,fmt.Errorf("candidate %d rejected by %s Domain Policy: %w",index,p.policy.Name(),err)
		}
		// Only trusted integration metadata is persisted. Provider-generated
		// free-form metadata is intentionally excluded until a typed Extension
		// owns evidence/provenance retention rules.
		metadata:=map[string]string{}
		metadata["domain_policy"]=p.policy.Name()
		metadata["source_agent_id"]=event.AgentID
		metadata["source_session_id"]=event.SessionID
		metadata["source_event_id"]=event.EventID
		metadata["source_event_type"]=event.EventType
		if !event.OccurredAt.IsZero() { metadata["source_occurred_at"]=event.OccurredAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00") }
		

		idempotencyKey:=candidateIdempotencyKey(event,candidate)
		result,err:=p.memories.Create(ctx,coreapp.CreateMemoryInput{
			Type:candidate.Type,
			Content:candidate.Content,
			Scope:scope,
			Importance:candidate.Importance,
			Confidence:candidate.Confidence,
			Tags:candidate.Tags,
			Entities:candidate.Entities,
			Metadata:metadata,
			SourceRef:sourceRef,
			SourceRecordID:domain.RawRecordIDFor(event.AgentID,event.SessionID,event.Source.RecordID),
			IdempotencyKey:idempotencyKey,
		})
		if err!=nil { return 0,fmt.Errorf("persist candidate %d from event %q: %w",index,event.EventID,err) }
		if !result.Duplicate { created++ }
	}
	return created,nil
}

func toPolicyContext(event contract.SessionEvent) policycontract.EventContext {
	return policycontract.EventContext{
		AgentID:event.AgentID,
		SessionID:event.SessionID,
		EventID:event.EventID,
		EventType:event.EventType,
		Actor:event.Actor,
		Content:event.Content,
		SourceRef:event.Source.URI+"#"+event.Source.RecordID,
		Metadata:copyMetadata(event.Metadata),
	}
}


func safeExtractionMetadata(input map[string]string) map[string]string {
	// Only adapter-specific semantic labels are sent to the LLM. Local paths,
	// cursors, fingerprints, and arbitrary metadata are excluded by default.
	allowed:=map[string]bool{
		"pi.entry_type":true,
		"pi.parent_id":true,
		"pi.custom_type":true,
		"source_format":true,
	}
	output:=make(map[string]string)
	for key,value:=range input {
		if allowed[key] { output[key]=value }
	}
	return output
}

func copyMetadata(input map[string]string) map[string]string {
	output:=make(map[string]string,len(input))
	for key,value:=range input { output[key]=value }
	return output
}

func stableCandidates(input []domain.MemoryCandidate) []domain.MemoryCandidate {
	candidates:=append([]domain.MemoryCandidate(nil),input...)
	for index:=range candidates {
		candidates[index].Content=strings.TrimSpace(candidates[index].Content)
		candidates[index].Tags=append([]string(nil),candidates[index].Tags...)
		candidates[index].Entities=append([]string(nil),candidates[index].Entities...)
		sort.Strings(candidates[index].Tags)
		sort.Strings(candidates[index].Entities)
	}
	sort.SliceStable(candidates,func(i,j int)bool{
		if candidates[i].Type!=candidates[j].Type { return candidates[i].Type<candidates[j].Type }
		if candidates[i].Content!=candidates[j].Content { return candidates[i].Content<candidates[j].Content }
		if candidates[i].Importance!=candidates[j].Importance { return candidates[i].Importance>candidates[j].Importance }
		return candidates[i].Confidence>candidates[j].Confidence
	})
	output:=make([]domain.MemoryCandidate,0,len(candidates))
	seen:=make(map[string]bool,len(candidates))
	for _,candidate:=range candidates {
		key:=candidate.Type+"\x00"+candidate.Content
		if seen[key] { continue }
		seen[key]=true
		output=append(output,candidate)
	}
	return output
}

func candidateIdempotencyKey(event contract.SessionEvent,candidate domain.MemoryCandidate) string {
	identity:=struct {
		AgentID string
		SessionID string
		EventID string
		Type string
		Content string
		Confidence float64
		Importance float64
		Tags []string
		Entities []string
	}{
		AgentID:event.AgentID,
		SessionID:event.SessionID,
		EventID:event.EventID,
		Type:candidate.Type,
		Content:candidate.Content,
		Confidence:candidate.Confidence,
		Importance:candidate.Importance,
		Tags:candidate.Tags,
		Entities:candidate.Entities,
	}
	payload,_:=json.Marshal(identity)
	sum:=sha256.Sum256(payload)
	return "agent-event-candidate:"+hex.EncodeToString(sum[:])
}

var _ contract.EventProcessor = (*MemoryEventProcessor)(nil)
