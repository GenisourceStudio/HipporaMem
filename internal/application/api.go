// Package application defines the transport-neutral Hippora application API.
package application

import (
 "context"
 "time"

 agentcontract "hippora/internal/agent/contract"
 coreapp "hippora/internal/core/application"
 "hippora/internal/core/domain"
 agentruntime "hippora/internal/agent/runtime"
)

// IngestEventInput is a transport-neutral, normalized event submitted for
// Core-backed memory extraction (RUN-001/002 ingest seam). Raw session payloads
// must never be sent here; callers pass already-normalized event text.
type IngestEventInput struct {
 EventID string
 AgentID string
 SessionID string
 EventType string
 Actor string
 Content string
 OccurredAt time.Time
 SourceURI string
 SourceRecordID string
 Metadata map[string]string
}

// IngestEventResult reports how many durable Memories were derived from the event.
type IngestEventResult struct {
 EventID string `json:"event_id"`
 Created int `json:"created"`
 Status string `json:"status"`
 Duplicate bool `json:"duplicate,omitempty"`
}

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
 IngestEvent(context.Context, IngestEventInput) (IngestEventResult, error)
}

// ToSessionEvent converts a transport-neutral ingest input into the agent contract event.
func (in IngestEventInput) ToSessionEvent() agentcontract.SessionEvent {
 return agentcontract.SessionEvent{
  EventID:in.EventID, AgentID:in.AgentID, SessionID:in.SessionID, EventType:in.EventType,
  Actor:in.Actor, Content:in.Content, OccurredAt:in.OccurredAt,
  Source:agentcontract.SourceLocator{URI:in.SourceURI,RecordID:in.SourceRecordID}, Metadata:in.Metadata,
 }
}
