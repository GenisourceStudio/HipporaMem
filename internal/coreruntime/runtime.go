// Package coreruntime composes the storage-backed Core application for the
// standalone, HTTP-only runtime. Agent ingestion is intentionally not started
// by this composition root.
package coreruntime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	agentruntime "hippora/internal/agent/runtime"
	"hippora/internal/application"
	"hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// Runtime owns the Core SQLite connection and implements the transport-neutral
// application API consumed by HTTP and other trusted local transports.
type Runtime struct {
	store        *sqlitecore.Store
	memories     *coreapp.MemoryService
	retrieval    *coreapp.RetrievalService
	vectorIndex  *sqlitevector.Index
	worker       *worker.Worker
	workerCancel context.CancelFunc
}

var _ = sqlitevector.Index{}

var _ application.API = (*Runtime)(nil)

// Options configures optional Core runtime features. The zero value is the
// default runtime (no reranker; retrieval order unchanged).
type Options struct {
	// Reranker optionally reorders the fused candidate set after RRF.
	Reranker ports.MemoryReranker
	// Vector optionally adds a semantic vector retrieval route (plus the
	// metadata routes) to the standalone Core HTTP runtime.
	Vector VectorOptions
	// IntentWeighting enables intent-weighted RRF (opt-in; default unchanged).
	IntentWeighting bool
	// BackgroundWorker optionally runs the unified Background Worker in-process.
	BackgroundWorker BackgroundWorkerOptions
}

// BackgroundWorkerOptions configures the in-process Background Worker.
// ConsolidationWorkerConfig configures the optional ConsolidationTask in the
// in-process worker. Prepare-only: high-risk actions still require approval.
type ConsolidationWorkerConfig struct {
	LLMBaseURL      string
	LLMModel        string
	LLMToken        string
	MaxTokens       int
	MatchLimit      int
	MinConfidence   float64
	RequireApproval bool
}

type BackgroundWorkerOptions struct {
	Enabled           bool
	Interval          time.Duration
	BatchSize         int
	Tasks             worker.TaskConfig
	DecayHalfLifeDays float64
	DecayFloor        float64
	DecayGraceDays    float64
	// Consolidation configures the optional ConsolidationTask. Nil = disabled
	// even if Tasks.Consolidation is true (no LLM wired).
	Consolidation *ConsolidationWorkerConfig
}

// Open initializes the Core schema and builds the canonical FTS5-backed
// application services. Optional vector routes can be added by a richer
// composition root without changing the transport contract.
func Open(ctx context.Context, databasePath string) (*Runtime, error) {
	return OpenWithOptions(ctx, databasePath, Options{})
}

// OpenWithOptions is Open plus optional behavior (for example a reranker).
func OpenWithOptions(ctx context.Context, databasePath string, options Options) (*Runtime, error) {
	store, err := sqlitecore.Open(ctx, databasePath)
	if err != nil {
		return nil, err
	}
	var vectorIndex *sqlitevector.Index
	var vectorRoute ports.MemorySearchRoute
	if options.Vector.enabled() {
		idx, adapter, err := openVectorRoute(ctx, databasePath, options.Vector, store)
		if err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("initialize optional Vector Retrieval: %w", err)
		}
		vectorIndex = idx
		vectorRoute = adapter
	}
	var retrieval *coreapp.RetrievalService
	if vectorRoute != nil {
		// Vector enabled: mirror bootstrap's route set (metadata routes + vector).
		metadataRoutes, err := coreapp.NewMetadataSearchRoutes(store)
		if err != nil {
			_ = vectorIndex.Close()
			_ = store.Close()
			return nil, err
		}
		routes := make([]ports.MemorySearchRoute, 0, len(metadataRoutes)+1)
		routes = append(routes, metadataRoutes...)
		routes = append(routes, vectorRoute)
		if options.Reranker != nil {
			retrieval, err = coreapp.NewRetrievalServiceWithRoutesAndReranker(store, routes, options.Reranker)
		} else {
			retrieval, err = coreapp.NewRetrievalServiceWithRoutes(store, routes)
		}
		if err != nil {
			_ = vectorIndex.Close()
			_ = store.Close()
			return nil, err
		}
	} else if options.Reranker != nil {
		retrieval, err = coreapp.NewRetrievalServiceWithRoutesAndReranker(store, nil, options.Reranker)
		if err != nil {
			_ = store.Close()
			return nil, err
		}
	} else {
		retrieval = coreapp.NewRetrievalService(store)
	}
	if options.IntentWeighting && retrieval != nil {
		retrieval.WithIntentWeighting(true)
	}
	var memoryOptions []ports.MemoryVectorIndexer
	if vectorRoute != nil {
		if idx, ok := vectorRoute.(ports.MemoryVectorIndexer); ok {
			memoryOptions = append(memoryOptions, idx)
		}
	}
	memories := coreapp.NewMemoryService(store, nil, memoryOptions...)
	// Background Worker design: automatic weak-edge builder at write time.
	rb := coreapp.NewRelationBuilder(store, nil, coreapp.DefaultRelationBuilderConfig()).
		WithFacetSearch(store).WithSourceRecordLookup(store)
	if va, ok := vectorRoute.(interface{ Embedder() ports.VectorEmbedder }); ok && va.Embedder() != nil {
		emb := va.Embedder()
		rb.WithEmbedder(func(ctx context.Context, text string) (ports.Vector, error) { return emb.Embed(ctx, text) })
	}
	memories.WithRelationBuilder(rb)
	rt := &Runtime{
		store:       store,
		memories:    memories,
		retrieval:   retrieval,
		vectorIndex: vectorIndex,
	}
	if options.BackgroundWorker.Enabled {
		rt.worker = buildBackgroundWorker(ctx, databasePath, store, memories, retrieval, options.BackgroundWorker)
	}
	return rt, nil
}

func (r *Runtime) CreateMemory(ctx context.Context, input coreapp.CreateMemoryInput) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil {
		return coreapp.MemoryResult{}, errors.New("Core runtime is closed")
	}
	return r.memories.Create(ctx, input)
}
func (r *Runtime) GetMemory(ctx context.Context, id domain.MemoryID) (domain.Memory, error) {
	if r == nil || r.memories == nil {
		return domain.Memory{}, errors.New("Core runtime is closed")
	}
	return r.memories.Get(ctx, id)
}
func (r *Runtime) UpdateMemory(ctx context.Context, id domain.MemoryID, input coreapp.UpdateMemoryInput) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil {
		return coreapp.MemoryResult{}, errors.New("Core runtime is closed")
	}
	return r.memories.Update(ctx, id, input)
}
func (r *Runtime) ArchiveMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil {
		return coreapp.MemoryResult{}, errors.New("Core runtime is closed")
	}
	return r.memories.Archive(ctx, id, key)
}
func (r *Runtime) RestoreMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil {
		return coreapp.MemoryResult{}, errors.New("Core runtime is closed")
	}
	return r.memories.Restore(ctx, id, key)
}
func (r *Runtime) DeleteMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil {
		return coreapp.MemoryResult{}, errors.New("Core runtime is closed")
	}
	return r.memories.Delete(ctx, id, key)
}
func (r *Runtime) Recall(ctx context.Context, input coreapp.RetrievalInput) (coreapp.RetrievalResult, error) {
	if r == nil || r.retrieval == nil {
		return coreapp.RetrievalResult{}, errors.New("Core runtime is closed")
	}
	return r.retrieval.Search(ctx, input)
}

// Sync is not part of the HTTP-only runtime. Pi/Agent session synchronization
// belongs to the full Agent Orchestrator composition root.
func (r *Runtime) Sync(context.Context) ([]agentruntime.SessionSyncResult, error) {
	return nil, errors.New("Agent session sync is unavailable in the HTTP-only Core runtime")
}

// IngestEvent is not part of the HTTP-only Core runtime: event extraction
// requires the Domain Policy router and an LLM extractor, which live in the
// full Agent Orchestrator composition root.
func (r *Runtime) IngestEvent(context.Context, application.IngestEventInput) (application.IngestEventResult, error) {
	return application.IngestEventResult{}, errors.New("event ingestion is unavailable in the HTTP-only Core runtime; use the Agent Orchestrator")
}

func (r *Runtime) Close() error {
	if r == nil || r.store == nil {
		return nil
	}
	if r.workerCancel != nil {
		r.workerCancel()
		r.workerCancel = nil
	}
	if r.worker != nil {
		_ = r.worker.Close()
		r.worker = nil
	}
	store := r.store
	r.store = nil
	r.memories = nil
	r.retrieval = nil
	if r.vectorIndex != nil {
		_ = r.vectorIndex.Close()
		r.vectorIndex = nil
	}
	return store.Close()
}
