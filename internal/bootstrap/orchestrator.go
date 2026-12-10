// Package bootstrap is the composition root for the local Agent-to-Core
// pipeline. It wires concrete adapters around the independent Core contracts.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/llmcore"
	"hippora/internal/adapters/sqliteagent"
	"hippora/internal/adapters/sqlitecore"
	piadapter "hippora/internal/agent/adapters/pi"
	agentapp "hippora/internal/agent/application"
	agentruntime "hippora/internal/agent/runtime"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	policycontract "hippora/internal/domainpolicy/contract"
	policyregistry "hippora/internal/domainpolicy/registry"
)

type Config struct {
	DatabasePath string
	PiSessionDir string

	LLMBaseURL string
	LLMToken string
	LLMModel string
	LLMTimeoutSeconds int
	LLMMaxRetries int
	ExtractionMaxTokens int

	// Policies and Routes are explicit static configuration. No runtime plugin
	// discovery or implicit default policy is performed.
	Policies []policycontract.Policy
	Routes []policyregistry.Route
}

type Orchestrator struct {
	core *sqlitecore.Store
	checkpoints *sqliteagent.CheckpointStore
	runtime *agentruntime.Runtime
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

	checkpoints,err:=sqliteagent.OpenCheckpointStore(ctx,config.DatabasePath)
	if err!=nil { return nil,fmt.Errorf("open Agent Checkpoint Store: %w",err) }
	defer func(){if failed { _=checkpoints.Close() }}()

	llmOptions:=llm.Options{
		BaseURL:config.LLMBaseURL,
		Token:config.LLMToken,
		Model:config.LLMModel,
		MaxRetries:config.LLMMaxRetries,
	}
	if config.LLMTimeoutSeconds>0 {
		llmOptions.Timeout = time.Duration(config.LLMTimeoutSeconds)*time.Second
	}
	client:=llm.New(llmOptions)
	extractor,err:=llmcore.NewMemoryExtractor(client,config.ExtractionMaxTokens)
	if err!=nil { return nil,fmt.Errorf("create Memory Extractor: %w",err) }

	piAdapter,err:=piadapter.New(piadapter.Options{SessionDir:config.PiSessionDir})
	if err!=nil { return nil,fmt.Errorf("create Pi Agent Adapter: %w",err) }

	memories:=coreapp.NewMemoryService(core,nil)
	processor,err:=agentapp.NewRoutedMemoryEventProcessor(memories,extractor,router)
	if err!=nil { return nil,fmt.Errorf("create routed Memory Event Processor: %w",err) }
	runtime,err:=agentruntime.New(piAdapter,checkpoints,processor)
	if err!=nil { return nil,fmt.Errorf("create Agent Runtime: %w",err) }

	failed=false
	return &Orchestrator{core:core,checkpoints:checkpoints,runtime:runtime},nil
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

func (o *Orchestrator) Close() error {
	if o==nil { return nil }
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed { return nil }
	o.closed=true
	var checkpointErr,coreErr error
	if o.checkpoints!=nil { checkpointErr=o.checkpoints.Close() }
	if o.core!=nil { coreErr=o.core.Close() }
	return errors.Join(checkpointErr,coreErr)
}
