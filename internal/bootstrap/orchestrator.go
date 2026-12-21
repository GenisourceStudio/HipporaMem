// Package bootstrap is the composition root for the local Agent-to-Core
// pipeline. It wires concrete adapters around the independent Core contracts.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hippora/internal/application"
	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/llmcore"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqliteagent"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/storage"
	piadapter "hippora/internal/agent/adapters/pi"
	agentregistry "hippora/internal/agent/adapters/registry"
	agentapp "hippora/internal/agent/application"
	agentruntime "hippora/internal/agent/runtime"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	"hippora/internal/consolidation/adapters/coreretrieval"
	"hippora/internal/consolidation/adapters/llmadjudicator"
	"hippora/internal/consolidation/adapters/sqliteplan"
	consolidationports "hippora/internal/consolidation/ports"
	consolidationapp "hippora/internal/consolidation/application"
	consolidationdomain "hippora/internal/consolidation/domain"
	policycontract "hippora/internal/domainpolicy/contract"
	policyregistry "hippora/internal/domainpolicy/registry"
)

type Config struct {
	DatabasePath string
	PiSessionDir string
	PiWorkspacePaths []string
	PiBatchSize int
	PiMaxRecordBytes int

	LLMBaseURL string
	LLMToken string
	LLMModel string
	LLMTimeoutSeconds int
	LLMMaxRetries int
	ExtractionMaxTokens int
	// ExtractionMaxCandidates is the per-event candidate ceiling.
	// Zero preserves the processor's existing default of 20.
	ExtractionMaxCandidates int
	ConsolidationMaxTokens int
	ConsolidationMatchLimit int
	ConsolidationMinConfidence float64
	ConsolidationRequireApproval bool

	// Vector retrieval is optional. An empty provider keeps the default FTS5
	// route only. Supported providers are "lexvec" and "ollama".
	EmbeddingProvider string
	EmbeddingBaseURL string
	EmbeddingModel string
	EmbeddingTimeoutSeconds int
	VectorMinSimilarity *float64

	// Policies and Routes are explicit static configuration. No runtime plugin
	// discovery or implicit default policy is performed.
	Policies []policycontract.Policy
	Routes []policyregistry.Route

	// RetrievalReranker is an optional, opt-in reranker applied after RRF
	// fusion. Nil keeps the existing retrieval order (default).
	RetrievalReranker ports.MemoryReranker
	// IntentWeighting enables lightweight intent-weighted RRF (opt-in).
	IntentWeighting bool

	// AgentRegistry, when supplied, receives the deterministic Identity for
	// the configured Pi adapter/source root during Open. It is optional so
	// existing composition roots are unchanged (AGT-006 runtime wiring).
	AgentRegistry *agentregistry.Registry
}

type Orchestrator struct {
	core *sqlitecore.Store
	checkpoints *sqliteagent.CheckpointStore
	vectorIndex *sqlitevector.Index
	vectorAdapter *vectorroute.Adapter
	retrieval *coreapp.RetrievalService
	memories *coreapp.MemoryService
	consolidation *consolidationapp.Service
	planRepository *sqliteplan.Repository
	runtime *agentruntime.Runtime
	processor *agentapp.RoutedMemoryEventProcessor
	agentRegistry *agentregistry.Registry
	closed bool
	mu sync.RWMutex
}

func Open(ctx context.Context,config Config)(*Orchestrator,error) {
	if err:=validateConfig(config);err!=nil { return nil,err }

	policies,err:=policyregistry.New(config.Policies...)
	if err!=nil { return nil,fmt.Errorf("build static Domain Policy Registry: %w",err) }
	router,err:=policyregistry.NewRouter(policies,config.Routes)
	if err!=nil { return nil,fmt.Errorf("build static Domain Policy Router: %w",err) }

	core,err:=sqlitecore.Open(ctx,config.DatabasePath)
	if err!=nil { return nil,fmt.Errorf("open Core Storage: %w",err) }
	failed:=true
	defer func(){if failed { _=core.Close() }}()

	planRepository,err:=sqliteplan.Open(ctx,config.DatabasePath)
	if err!=nil { return nil,fmt.Errorf("open Consolidation Plan Repository: %w",err) }
	defer func(){if failed { _=planRepository.Close() }}()

	checkpoints,err:=sqliteagent.OpenCheckpointStore(ctx,config.DatabasePath)
	if err!=nil { return nil,fmt.Errorf("open Agent Checkpoint Store: %w",err) }
	defer func(){if failed { _=checkpoints.Close() }}()

	var vectorIndex *sqlitevector.Index
	var vectorAdapter *vectorroute.Adapter
	defer func(){if failed && vectorIndex!=nil { _=vectorIndex.Close() }}()
	if strings.TrimSpace(config.EmbeddingProvider)!="" {
		vectorIndex,vectorAdapter,err=openVectorAdapter(ctx,config,core)
		if err!=nil { return nil,fmt.Errorf("initialize optional Vector Retrieval: %w",err) }
	}

	llmOptions:=llm.Options{
		BaseURL:config.LLMBaseURL,
		Token:config.LLMToken,
		Model:config.LLMModel,
		MaxRetries:config.LLMMaxRetries,
	}
	if config.LLMTimeoutSeconds>0 {
		llmOptions.Timeout=time.Duration(config.LLMTimeoutSeconds)*time.Second
	}
	client:=llm.New(llmOptions)
	extractor,err:=llmcore.NewMemoryExtractor(client,config.ExtractionMaxTokens)
	if err!=nil { return nil,fmt.Errorf("create Memory Extractor: %w",err) }

	piAdapter,err:=piadapter.New(piadapter.Options{
		SessionDir:config.PiSessionDir,
		WorkspacePaths:config.PiWorkspacePaths,
		MaxRecords:config.PiBatchSize,
		MaxRecordBytes:config.PiMaxRecordBytes,
	})
	if err!=nil { return nil,fmt.Errorf("create Pi Agent Adapter: %w",err) }

	// AGT-006: register the configured Pi instance so AgentID and InstanceID
	// are available to transports that need stable agent identity.
	if config.AgentRegistry!=nil {
		root,err:=filepath.Abs(config.PiSessionDir)
		if err!=nil { return nil,fmt.Errorf("resolve Pi session dir for Agent registry: %w",err) }
		if _,err:=config.AgentRegistry.Register(agentregistry.Registration{
			AgentType:agentregistry.TypePi,AdapterName:piAdapter.Name(),SourceRoot:root,
		});err!=nil { return nil,fmt.Errorf("register Pi Agent identity: %w",err) }
	}

	var memories *coreapp.MemoryService
	if vectorAdapter!=nil {
		memories=coreapp.NewMemoryService(core,nil,vectorAdapter)
	} else {
		memories=coreapp.NewMemoryService(core,nil)
	}
	// Background Worker design: automatic weak-edge builder at write time.
	relationBuilder:=coreapp.NewRelationBuilder(core,nil,coreapp.DefaultRelationBuilderConfig()).
		WithFacetSearch(core).
		WithSourceRecordLookup(core)
	if vectorAdapter!=nil && vectorAdapter.Embedder()!=nil {
		embedder:=vectorAdapter.Embedder()
		relationBuilder.WithEmbedder(func(ctx context.Context,text string)(ports.Vector,error){
			return embedder.Embed(ctx,text)
		})
	}
	// Causal candidates are LLM-adjudicated (Mnemon-style: cheap keyword+overlap
	// discovery, LLM decides the edge).
	if judge, jerr := llmcore.NewCausalJudge(client, 256); jerr == nil {
		relationBuilder.WithCausalJudge(judge)
	}
	memories.WithRelationBuilder(relationBuilder)
	processor,err:=agentapp.NewRoutedMemoryEventProcessor(memories,extractor,router)
	if err!=nil { return nil,fmt.Errorf("create routed Memory Event Processor: %w",err) }
	processor.WithMaxCandidates(config.ExtractionMaxCandidates)
	runtime,err:=agentruntime.New(piAdapter,checkpoints,processor)
	if err!=nil { return nil,fmt.Errorf("create Agent Runtime: %w",err) }
	// Dual-layer storage: persist the lossless raw source record before it is
	// normalized (Core keeps the original turn text).
	runtime.WithRawRecordSink(sqlitecore.NewRawRecordSink(core))

	metadataRoutes,err:=coreapp.NewMetadataSearchRoutes(core)
	if err!=nil { return nil,fmt.Errorf("create metadata Retrieval routes: %w",err) }
	vectorRoutes:=make([]ports.MemorySearchRoute,0,len(metadataRoutes)+1)
	vectorRoutes=append(vectorRoutes,metadataRoutes...)
	if vectorAdapter!=nil { vectorRoutes=append(vectorRoutes,vectorAdapter) }
	retrieval,err:=coreapp.NewRetrievalServiceWithRoutesAndReranker(core,vectorRoutes,config.RetrievalReranker)
	if err!=nil { return nil,fmt.Errorf("create Core Retrieval Service: %w",err) }
	if config.IntentWeighting { retrieval.WithIntentWeighting(true) }

	matcher,err:=coreretrieval.NewMatcher(retrieval)
	if err!=nil { return nil,fmt.Errorf("create Consolidation Matcher: %w",err) }
	adjudicationProvider,err:=llmadjudicator.NewLLMProvider(client)
	if err!=nil { return nil,fmt.Errorf("create Consolidation LLM Provider: %w",err) }
	adjudicator,err:=llmadjudicator.New(adjudicationProvider,config.ConsolidationMaxTokens)
	if err!=nil { return nil,fmt.Errorf("create Consolidation Adjudicator: %w",err) }
	var vectorIndexer ports.MemoryVectorIndexer
	if vectorAdapter!=nil { vectorIndexer=vectorAdapter }
	consolidationExecutor:=coreapp.NewConsolidationExecutor(core,nil,vectorIndexer)
	executionPolicy := consolidationports.ExecutionPolicy(consolidationports.AllowPreparedExecution{})
	if config.ConsolidationRequireApproval {
		executionPolicy = consolidationports.RequireHumanApproval{}
	}
	consolidationService,err:=consolidationapp.NewService(matcher,adjudicator,consolidationExecutor,consolidationapp.Options{
		MatchLimit:config.ConsolidationMatchLimit,
		MinConfidence:config.ConsolidationMinConfidence,
		PlanRepository:planRepository,
		ExecutionPolicy:executionPolicy,
	})
	if err!=nil { return nil,fmt.Errorf("create Consolidation Application: %w",err) }

	failed=false
	return &Orchestrator{
		core:core,
		checkpoints:checkpoints,
		vectorIndex:vectorIndex,
		vectorAdapter:vectorAdapter,
		retrieval:retrieval,
		memories:memories,
		consolidation:consolidationService,
		planRepository:planRepository,
		runtime:runtime,
		processor:processor,
		agentRegistry:config.AgentRegistry,
	},nil
}

func openVectorAdapter(ctx context.Context,config Config,core *sqlitecore.Store)(*sqlitevector.Index,*vectorroute.Adapter,error) {
	var provider interface { storage.Embedder; storage.VectorCodec }
	switch strings.ToLower(strings.TrimSpace(config.EmbeddingProvider)) {
	case "lexvec":
		provider=lexvec.NewEmbedder()
	case "ollama":
		timeout:=time.Duration(config.EmbeddingTimeoutSeconds)*time.Second
		ollamaEmbedder:=ollama.NewEmbedder(ollama.Options{
			BaseURL:config.EmbeddingBaseURL,
			Model:config.EmbeddingModel,
			Timeout:timeout,
		})
		if err:=ollamaEmbedder.Initialize(ctx);err!=nil {
			return nil,nil,fmt.Errorf("initialize Ollama embedding identity: %w",err)
		}
		provider=ollamaEmbedder
	default:
		return nil,nil,fmt.Errorf("unsupported Embedding provider %q",config.EmbeddingProvider)
	}
	bridge,err:=vectorbridge.New(provider)
	if err!=nil { return nil,nil,fmt.Errorf("create Core Vector Embedder bridge: %w",err) }
	index,err:=sqlitevector.Open(ctx,config.DatabasePath)
	if err!=nil { return nil,nil,fmt.Errorf("open SQLite Vector Index: %w",err) }
	adapter,err:=vectorroute.New(bridge,index,core)
	if err!=nil {
		_=index.Close()
		return nil,nil,fmt.Errorf("create Core Vector Adapter: %w",err)
	}
	if config.VectorMinSimilarity!=nil {
		adapter.WithMinimumSimilarity(*config.VectorMinSimilarity)
	}
	return index,adapter,nil
}

func validateConfig(config Config) error {
	if config.DatabasePath=="" { return errors.New("Core database path is required") }
	if config.LLMBaseURL=="" { return errors.New("LLM base URL is required") }
	if config.LLMToken=="" { return errors.New("LLM token is required") }
	if config.LLMModel=="" { return errors.New("LLM model is required") }
	if len(config.Policies)==0 { return errors.New("at least one static Domain Policy is required") }
	if len(config.Routes)==0 { return errors.New("at least one static Domain Policy route is required") }
	if config.LLMTimeoutSeconds<0 { return errors.New("LLM timeout must not be negative") }
	if config.LLMMaxRetries<0 { return errors.New("LLM max retries must not be negative") }
	if config.ExtractionMaxTokens<0 { return errors.New("extraction max tokens must not be negative") }
	if config.ExtractionMaxCandidates<0 { return errors.New("extraction maximum candidates must not be negative") }
	if config.EmbeddingTimeoutSeconds<0 { return errors.New("Embedding timeout must not be negative") }
	switch strings.ToLower(strings.TrimSpace(config.EmbeddingProvider)) {
	case "", "lexvec", "ollama":
	default:
		return fmt.Errorf("unsupported Embedding provider %q (supported: lexvec, ollama)",config.EmbeddingProvider)
	}
	if config.VectorMinSimilarity!=nil && (*config.VectorMinSimilarity < -1 || *config.VectorMinSimilarity > 1) {
		return errors.New("Vector minimum similarity must be within [-1,1]")
	}
	return nil
}

func (o *Orchestrator) Sync(ctx context.Context)([]agentruntime.SessionSyncResult,error) {
	if o==nil { return nil,errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return nil,errors.New("Agent Orchestrator is closed") }
	return o.runtime.SyncDiscoveredSessions(ctx)
}

func (o *Orchestrator) Search(ctx context.Context,input domain.MemorySearchRequest)([]domain.Memory,error) {
	if o==nil { return nil,errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return nil,errors.New("Agent Orchestrator is closed") }
	return o.core.SearchMemories(ctx,input)
}

// Recall invokes the configured multi-route Retrieval Service (FTS5,
// built-in metadata routes, and the optional Vector route) and returns fused
// results with Context Assembly.
func (o *Orchestrator) Recall(ctx context.Context,input coreapp.RetrievalInput)(coreapp.RetrievalResult,error) {
	if o==nil { return coreapp.RetrievalResult{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return coreapp.RetrievalResult{},errors.New("Agent Orchestrator is closed") }
	return o.retrieval.Search(ctx,input)
}

// RebuildVectorIndex backfills missing/stale vectors for existing Core
// Memories. It is explicit because Ollama backfills can be expensive.
func (o *Orchestrator) RebuildVectorIndex(ctx context.Context,batchSize int)(vectorroute.RebuildResult,error) {
	if o==nil { return vectorroute.RebuildResult{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return vectorroute.RebuildResult{},errors.New("Agent Orchestrator is closed") }
	if o.vectorAdapter==nil { return vectorroute.RebuildResult{},errors.New("Vector Retrieval is not enabled") }
	return o.vectorAdapter.Rebuild(ctx,batchSize)
}

// PrepareConsolidation explicitly runs matching and adjudication. Persist the
// returned immutable Plan if execution may need to be retried after a restart.
func (o *Orchestrator) PrepareConsolidation(ctx context.Context,scope domain.Scope,candidate domain.MemoryCandidate,idempotencyKey string)(consolidationdomain.Plan,error) {
	if o==nil { return consolidationdomain.Plan{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationdomain.Plan{},errors.New("Agent Orchestrator is closed") }
	if o.consolidation==nil { return consolidationdomain.Plan{},errors.New("Consolidation Application is not configured") }
	return o.consolidation.Prepare(ctx,scope,candidate,idempotencyKey)
}

// ExecuteConsolidationPlan applies a prepared immutable Plan. Reuse the exact
// same Plan and idempotency key for safe replay / post-commit vector repair.
func (o *Orchestrator) ExecuteConsolidationPlan(ctx context.Context,plan consolidationdomain.Plan,idempotencyKey string)(consolidationapp.Result,error) {
	if o==nil { return consolidationapp.Result{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationapp.Result{},errors.New("Agent Orchestrator is closed") }
	if o.consolidation==nil { return consolidationapp.Result{},errors.New("Consolidation Application is not configured") }
	return o.consolidation.ExecutePlan(ctx,plan,idempotencyKey)
}

// Consolidate is the one-shot convenience API. For reliable retries, persist
// its returned Plan and call ExecuteConsolidationPlan with that same Plan.
func (o *Orchestrator) Consolidate(ctx context.Context,scope domain.Scope,candidate domain.MemoryCandidate,idempotencyKey string)(consolidationapp.Result,error) {
	if o==nil { return consolidationapp.Result{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationapp.Result{},errors.New("Agent Orchestrator is closed") }
	if o.consolidation==nil { return consolidationapp.Result{},errors.New("Consolidation Application is not configured") }
	return o.consolidation.Consolidate(ctx,scope,candidate,idempotencyKey)
}

// GetConsolidationPlan retrieves a persisted plan and its lifecycle state.
func (o *Orchestrator) GetConsolidationPlan(ctx context.Context, planID string) (consolidationdomain.PlanRecord, error) {
	if o==nil { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is closed") }
	return o.consolidation.GetPlan(ctx,planID)
}

// ListConsolidationPlans returns lifecycle records for operational inspection.
func (o *Orchestrator) ListConsolidationPlans(ctx context.Context, filter consolidationdomain.PlanListFilter) ([]consolidationdomain.PlanRecord,error) {
	if o==nil { return nil,errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return nil,errors.New("Agent Orchestrator is closed") }
	return o.consolidation.ListPlans(ctx,filter)
}

// ListRecoverableConsolidationPlans discovers prepared/applied plans requiring
// explicit operator-driven resume or derived-index replay.
func (o *Orchestrator) ListRecoverableConsolidationPlans(ctx context.Context, limit int) ([]consolidationdomain.PlanRecord,error) {
	if o==nil { return nil,errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return nil,errors.New("Agent Orchestrator is closed") }
	return o.consolidation.ListRecoverablePlans(ctx,limit)
}

// ExecutePersistedConsolidationPlan resumes a persisted plan without requiring
// the original idempotency key. It never runs automatically at startup.
func (o *Orchestrator) ExecutePersistedConsolidationPlan(ctx context.Context, planID string) (consolidationapp.Result,error) {
	if o==nil { return consolidationapp.Result{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationapp.Result{},errors.New("Agent Orchestrator is closed") }
	return o.consolidation.ExecutePersistedPlan(ctx,planID)
}

// GetConsolidationPlanEvents returns append-only lifecycle audit events.
func (o *Orchestrator) GetConsolidationPlanEvents(ctx context.Context, planID string, limit int) ([]consolidationdomain.PlanEvent,error) {
	if o==nil { return nil,errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return nil,errors.New("Agent Orchestrator is closed") }
	return o.consolidation.GetPlanEvents(ctx,planID,limit)
}

// ApproveConsolidationPlan records a human approval without executing it.
func (o *Orchestrator) ApproveConsolidationPlan(ctx context.Context, planID, actor string) (consolidationdomain.PlanRecord,error) {
	if o==nil { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is closed") }
	return o.consolidation.ApprovePlan(ctx,planID,actor)
}

// RejectConsolidationPlan records an explicit human rejection.
func (o *Orchestrator) RejectConsolidationPlan(ctx context.Context, planID, reason string) (consolidationdomain.PlanRecord,error) {
	if o==nil { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is closed") }
	return o.consolidation.RejectPlan(ctx,planID,reason)
}

// MarkConsolidationPlanStale prevents execution of a plan whose source snapshots
// are no longer considered current.
func (o *Orchestrator) MarkConsolidationPlanStale(ctx context.Context, planID, reason string) (consolidationdomain.PlanRecord,error) {
	if o==nil { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is nil") }
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.closed { return consolidationdomain.PlanRecord{},errors.New("Agent Orchestrator is closed") }
	return o.consolidation.MarkPlanStale(ctx,planID,reason)
}


var _ application.API = (*Orchestrator)(nil)

func (o *Orchestrator) CreateMemory(ctx context.Context, input coreapp.CreateMemoryInput) (coreapp.MemoryResult, error) {
	if o == nil { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is closed") }
	return o.memories.Create(ctx, input)
}
func (o *Orchestrator) GetMemory(ctx context.Context, id domain.MemoryID) (domain.Memory, error) {
	if o == nil { return domain.Memory{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return domain.Memory{}, errors.New("Agent Orchestrator is closed") }
	return o.memories.Get(ctx, id)
}
func (o *Orchestrator) UpdateMemory(ctx context.Context, id domain.MemoryID, input coreapp.UpdateMemoryInput) (coreapp.MemoryResult, error) {
	if o == nil { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is closed") }
	return o.memories.Update(ctx, id, input)
}
func (o *Orchestrator) ArchiveMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if o == nil { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is closed") }
	return o.memories.Archive(ctx, id, key)
}
func (o *Orchestrator) RestoreMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if o == nil { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is closed") }
	return o.memories.Restore(ctx, id, key)
}
func (o *Orchestrator) DeleteMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if o == nil { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return coreapp.MemoryResult{}, errors.New("Agent Orchestrator is closed") }
	return o.memories.Delete(ctx, id, key)
}

// IngestEvent is the Core-backed ingest seam (RUN-001/002): it accepts a
// normalized event, runs the same Domain Policy + LLM extraction pipeline used
// by Pi Sync, and writes durable Memories through the Core MemoryService.
// Raw session payloads must never be passed here.
func (o *Orchestrator) IngestEvent(ctx context.Context, input application.IngestEventInput) (application.IngestEventResult, error) {
	if o == nil { return application.IngestEventResult{}, errors.New("Agent Orchestrator is nil") }
	o.mu.RLock(); defer o.mu.RUnlock()
	if o.closed { return application.IngestEventResult{}, errors.New("Agent Orchestrator is closed") }
	if strings.TrimSpace(input.EventID)=="" || strings.TrimSpace(input.AgentID)=="" ||
		strings.TrimSpace(input.SessionID)=="" || strings.TrimSpace(input.EventType)=="" ||
		strings.TrimSpace(input.Content)=="" || strings.TrimSpace(input.SourceRecordID)=="" {
		return application.IngestEventResult{}, errors.New("normalized event is missing stable identity, type, content or source locator")
	}
	if o.processor==nil { return application.IngestEventResult{}, errors.New("Core ingest processor is not configured") }
	created, err := o.processor.ProcessCount(ctx, input.ToSessionEvent())
	if err != nil { return application.IngestEventResult{}, err }
	return application.IngestEventResult{EventID: input.EventID, Created: created, Status: "processed"}, nil
}

// AgentRegistry returns the optional identity registry wired into this
// composition root (AGT-006). It is nil when the caller did not supply one.
func (o *Orchestrator) AgentRegistry() *agentregistry.Registry {
	if o == nil { return nil }
	return o.agentRegistry
}

func (o *Orchestrator) Close() error {
	if o==nil { return nil }
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed { return nil }
	o.closed=true
	var checkpointErr,vectorErr,planErr,coreErr error
	if o.checkpoints!=nil { checkpointErr=o.checkpoints.Close() }
	if o.vectorIndex!=nil { vectorErr=o.vectorIndex.Close() }
	if o.planRepository!=nil { planErr=o.planRepository.Close() }
	if o.core!=nil { coreErr=o.core.Close() }
	return errors.Join(checkpointErr,vectorErr,planErr,coreErr)
}
