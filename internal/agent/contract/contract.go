// Package contract defines the read-only boundary between Agent session sources
// and HipporaMem's in-memory Unified Session Event pipeline.
package contract

import (
	"context"
	"errors"
	"time"
)

var (
	ErrCheckpointNotFound = errors.New("agent checkpoint not found")
	ErrSourceChanged = errors.New("agent session source identity changed")
)

type Cursor struct { Value string }

type SessionRef struct {
	AgentID string
	SessionID string
	SourceID string
	Metadata map[string]string
}

type SourceLocator struct {
	URI string
	RecordID string
	Offset int64
	Metadata map[string]string
}

// RawRecord exists only while an Adapter batch is being processed. Its payload
// must never be copied into Core Storage or Checkpoint records.
type RawRecord struct {
	RecordID string
	Payload []byte
	CursorAfter Cursor
}

type ReadBatch struct {
	Records []RawRecord
	// Fingerprint identifies the stable source/session instance, not its
	// changing content length. Adapters define and document this identity.
	SourceFingerprint string
}

// SessionEvent is the normalized, in-memory input shared by all Agent adapters.
type SessionEvent struct {
	EventID string
	AgentID string
	SessionID string
	EventType string
	Actor string
	Content string
	OccurredAt time.Time
	Source SourceLocator
	Metadata map[string]string
}

type AgentAdapter interface {
	Name() string
	Discover(context.Context) ([]SessionRef, error)
	Read(context.Context, SessionRef, Cursor) (ReadBatch, error)
	Normalize(context.Context, SessionRef, RawRecord) ([]SessionEvent, error)
}

// Checkpoint stores only enough metadata to resume incremental reading. It
// deliberately has no RawRecord, Payload, or SessionEvent content field.
type Checkpoint struct {
	AdapterName string
	AgentID string
	SessionID string
	Cursor Cursor
	SourceFingerprint string
	LastEventKey string
	UpdatedAt time.Time
}

type CheckpointStore interface {
	Load(context.Context, SessionRef, string) (Checkpoint, error)
	Save(context.Context, Checkpoint) error
}

type EventProcessor interface {
	// Process must be idempotent by EventID / stable source identity. Runtime
	// may replay events when processing succeeds but checkpoint persistence fails.
	Process(context.Context, SessionEvent) error
}
