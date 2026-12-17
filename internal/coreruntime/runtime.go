// Package coreruntime composes the storage-backed Core application for the
// standalone, HTTP-only runtime. Agent ingestion is intentionally not started
// by this composition root.
package coreruntime

import (
	"context"
	"errors"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/application"
	agentruntime "hippora/internal/agent/runtime"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// Runtime owns the Core SQLite connection and implements the transport-neutral
// application API consumed by HTTP and other trusted local transports.
type Runtime struct {
	store *sqlitecore.Store
	memories *coreapp.MemoryService
	retrieval *coreapp.RetrievalService
}

var _ application.API = (*Runtime)(nil)

// Open initializes the Core schema and builds the canonical FTS5-backed
// application services. Optional vector routes can be added by a richer
// composition root without changing the transport contract.
func Open(ctx context.Context, databasePath string) (*Runtime, error) {
	store, err := sqlitecore.Open(ctx, databasePath)
	if err != nil {
		return nil, err
	}
	retrieval := coreapp.NewRetrievalService(store)
	return &Runtime{
		store: store,
		memories: coreapp.NewMemoryService(store, nil),
		retrieval: retrieval,
	}, nil
}

func (r *Runtime) CreateMemory(ctx context.Context, input coreapp.CreateMemoryInput) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil { return coreapp.MemoryResult{}, errors.New("Core runtime is closed") }
	return r.memories.Create(ctx, input)
}
func (r *Runtime) GetMemory(ctx context.Context, id domain.MemoryID) (domain.Memory, error) {
	if r == nil || r.memories == nil { return domain.Memory{}, errors.New("Core runtime is closed") }
	return r.memories.Get(ctx, id)
}
func (r *Runtime) UpdateMemory(ctx context.Context, id domain.MemoryID, input coreapp.UpdateMemoryInput) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil { return coreapp.MemoryResult{}, errors.New("Core runtime is closed") }
	return r.memories.Update(ctx, id, input)
}
func (r *Runtime) ArchiveMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil { return coreapp.MemoryResult{}, errors.New("Core runtime is closed") }
	return r.memories.Archive(ctx, id, key)
}
func (r *Runtime) RestoreMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil { return coreapp.MemoryResult{}, errors.New("Core runtime is closed") }
	return r.memories.Restore(ctx, id, key)
}
func (r *Runtime) DeleteMemory(ctx context.Context, id domain.MemoryID, key string) (coreapp.MemoryResult, error) {
	if r == nil || r.memories == nil { return coreapp.MemoryResult{}, errors.New("Core runtime is closed") }
	return r.memories.Delete(ctx, id, key)
}
func (r *Runtime) Recall(ctx context.Context, input coreapp.RetrievalInput) (coreapp.RetrievalResult, error) {
	if r == nil || r.retrieval == nil { return coreapp.RetrievalResult{}, errors.New("Core runtime is closed") }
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
	if r == nil || r.store == nil { return nil }
	store := r.store
	r.store = nil
	r.memories = nil
	r.retrieval = nil
	return store.Close()
}
