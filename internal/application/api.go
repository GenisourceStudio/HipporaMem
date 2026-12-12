// Package application defines the transport-neutral Hippora application API.
package application

import (
 "context"
 coreapp "hippora/internal/core/application"
 "hippora/internal/core/domain"
 agentruntime "hippora/internal/agent/runtime"
)

// API is the single application boundary shared by HTTP, MCP, CLI and local clients.
// It is an internal trusted-process contract; transports must resolve authorization
// and visible scopes before exposing memory reads to callers.
type API interface {
 CreateMemory(context.Context, coreapp.CreateMemoryInput) (coreapp.MemoryResult, error)
 GetMemory(context.Context, domain.MemoryID) (domain.Memory, error)
 UpdateMemory(context.Context, domain.MemoryID, coreapp.UpdateMemoryInput) (coreapp.MemoryResult, error)
 ArchiveMemory(context.Context, domain.MemoryID, string) (coreapp.MemoryResult, error)
 RestoreMemory(context.Context, domain.MemoryID, string) (coreapp.MemoryResult, error)
 DeleteMemory(context.Context, domain.MemoryID, string) (coreapp.MemoryResult, error)
 Recall(context.Context, coreapp.RetrievalInput) (coreapp.RetrievalResult, error)
 Sync(context.Context) ([]agentruntime.SessionSyncResult, error)
}
