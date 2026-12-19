package application

import (
	"context"
	"errors"

	"hippora/internal/agent/contract"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/ports"
	policycontract "hippora/internal/domainpolicy/contract"
	policyregistry "hippora/internal/domainpolicy/registry"
)

type DomainPolicyResolver interface {
	Resolve(policycontract.EventContext) (policycontract.Policy,error)
}

// RoutedMemoryEventProcessor selects a static Domain Policy for each session
// event. One Agent Runtime can safely process multiple workspaces and personal
// sessions without selecting a single domain globally for the whole Agent.
type RoutedMemoryEventProcessor struct {
	memories *coreapp.MemoryService
	extractor ports.MemoryExtractor
	router DomainPolicyResolver
	maxCandidates int
}

func NewRoutedMemoryEventProcessor(
	memories *coreapp.MemoryService,
	extractor ports.MemoryExtractor,
	router DomainPolicyResolver,
)(*RoutedMemoryEventProcessor,error) {
	if memories==nil { return nil,errors.New("Core Memory Service is required") }
	if extractor==nil { return nil,errors.New("Memory Extractor is required") }
	if router==nil { return nil,errors.New("Domain Policy Router is required") }
	return &RoutedMemoryEventProcessor{
		memories:memories,extractor:extractor,router:router,maxCandidates:20,
	},nil
}

func NewStaticRoutedMemoryEventProcessor(
	memories *coreapp.MemoryService,
	extractor ports.MemoryExtractor,
	registry *policyregistry.Registry,
	routes []policyregistry.Route,
)(*RoutedMemoryEventProcessor,error) {
	router,err:=policyregistry.NewRouter(registry,routes)
	if err!=nil { return nil,err }
	return NewRoutedMemoryEventProcessor(memories,extractor,router)
}

func (p *RoutedMemoryEventProcessor) WithMaxCandidates(limit int) *RoutedMemoryEventProcessor {
	if limit>0 { p.maxCandidates=limit }
	return p
}

func (p *RoutedMemoryEventProcessor) Process(ctx context.Context,event contract.SessionEvent) error {
	_,err:=p.ProcessCount(ctx,event)
	return err
}

// ProcessCount routes the event and returns the number of durable Memories
// created (idempotent replays return 0).
func (p *RoutedMemoryEventProcessor) ProcessCount(ctx context.Context,event contract.SessionEvent) (int,error) {
	if p==nil || p.memories==nil || p.extractor==nil || p.router==nil {
		return 0,errors.New("Routed Agent Memory Event Processor is not configured")
	}
	policy,err:=p.router.Resolve(policycontract.EventContext{
		AgentID:event.AgentID,
		SessionID:event.SessionID,
		EventID:event.EventID,
		EventType:event.EventType,
		Actor:event.Actor,
		Content:event.Content,
		SourceRef:event.Source.URI+"#"+event.Source.RecordID,
		Metadata:copyMetadata(event.Metadata),
	})
	if err!=nil { return 0,err }
	processor,err:=NewMemoryEventProcessor(p.memories,p.extractor,policy)
	if err!=nil { return 0,err }
	processor.WithMaxCandidates(p.maxCandidates)
	return processor.ProcessCount(ctx,event)
}

var _ contract.EventProcessor = (*RoutedMemoryEventProcessor)(nil)
