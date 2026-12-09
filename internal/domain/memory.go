// Package domain defines the Hippora unified memory model: the business
// objects and value types that the Cognitive Core operates on. The domain
// model must not depend on any specific database, LLM provider, embedding
// provider, or agent runtime (see docs 04 and 10).
//
// Round 1 implements only the P0 objects required for Memory Foundation:
// Memory, MemoryVersion, Source, Event, and Job. Entity / Relation / Conflict
// are deferred to later stages to avoid premature abstraction.
package domain

import "time"

// ID is an opaque unique identifier (UUID string) for domain objects.
type ID string

// String returns the raw string form of the identifier.
func (id ID) String() string { return string(id) }

// CognitiveType is the first classification axis: what kind of cognition the
// memory represents (semantic, episodic, procedural, ...).
type CognitiveType string

// ContentCategory is the second classification axis: what the content is
// about (project_fact, user_preference, decision, ...).
//
// CognitiveType and ContentCategory are deliberately separate axes and must
// not be merged (docs 03 §4, docs 04 §4).
type ContentCategory string

// LifecycleStatus is the memory lifecycle state (docs 08 §3). The state
// machine is enforced by the Lifecycle Policy Engine (docs 08 §13).
type LifecycleStatus string

const (
	StatusCandidate     LifecycleStatus = "candidate"
	StatusPendingReview LifecycleStatus = "pending_review"
	StatusActive        LifecycleStatus = "active"
	StatusSuperseded    LifecycleStatus = "superseded"
	StatusArchived      LifecycleStatus = "archived"
	StatusExpired       LifecycleStatus = "expired"
	StatusRejected      LifecycleStatus = "rejected"
	StatusDeleted       LifecycleStatus = "deleted"
)

// Valid reports whether s is a recognized lifecycle status.
func (s LifecycleStatus) Valid() bool {
	switch s {
	case StatusCandidate, StatusPendingReview, StatusActive, StatusSuperseded,
		StatusArchived, StatusExpired, StatusRejected, StatusDeleted:
		return true
	}
	return false
}

// IsCurrent reports whether the memory should participate in default retrieval
// (docs 08 §3): only active, candidate, and pending_review are "current".
// superseded/expired/rejected/archived are historical or invalid; deleted is
// terminal.
func (s LifecycleStatus) IsCurrent() bool {
	switch s {
	case StatusActive, StatusCandidate, StatusPendingReview:
		return true
	}
	return false
}

// TransitionAllowed reports whether moving from s to target is a legal
// lifecycle transition (docs 08 §4). It is a strict whitelist: any transition
// not explicitly listed is rejected.
func (s LifecycleStatus) TransitionAllowed(target LifecycleStatus) bool {
	if !target.Valid() {
		return false
	}
	switch s {
	case StatusCandidate:
		return target == StatusActive || target == StatusPendingReview || target == StatusRejected
	case StatusPendingReview:
		return target == StatusActive || target == StatusRejected
	case StatusActive:
		return target == StatusActive || target == StatusSuperseded || target == StatusArchived || target == StatusExpired || target == StatusDeleted
	case StatusSuperseded:
		return target == StatusArchived
	case StatusArchived:
		return target == StatusActive || target == StatusDeleted
	case StatusExpired:
		return target == StatusArchived
	case StatusRejected:
		return target == StatusDeleted
	case StatusDeleted:
		return false // terminal
	}
	return false
}

// ScopeType defines where a memory is visible within one personal memory space.
type ScopeType string

const (
	ScopePersonal     ScopeType = "personal"
	ScopeProject      ScopeType = "project"
	ScopeAgentPrivate ScopeType = "agent_private"
)

// Valid reports whether the scope type is recognized.
func (s ScopeType) Valid() bool {
	return s == ScopePersonal || s == ScopeProject || s == ScopeAgentPrivate
}

// Memory is the canonical memory record (docs 04 §3.1, docs 06 §4.1).
// JSON tags match the API contract in docs 13 §6.
type Memory struct {
	ID                ID              `json:"id"`
	ScopeType         ScopeType       `json:"scope_type"`
	AgentID           string          `json:"agent_id"`
	ProjectID         string          `json:"project_id"`
	CognitiveType     CognitiveType   `json:"cognitive_type"`
	ContentCategory   ContentCategory `json:"content_category"`
	Content           string          `json:"content"`
	NormalizedContent string          `json:"normalized_content"`
	Confidence        float64         `json:"confidence"`
	Importance        float64         `json:"importance"`
	Status            LifecycleStatus `json:"status"`
	ValidFrom         *time.Time      `json:"valid_from"` // factual validity window
	ValidUntil        *time.Time      `json:"valid_until"`
	CreatedAt         time.Time       `json:"created_at"` // system record time
	UpdatedAt         time.Time       `json:"updated_at"`
	LastAccessedAt    *time.Time      `json:"last_accessed_at,omitempty"`
	AccessCount       int             `json:"access_count"`
	CurrentVersion    int             `json:"current_version"`
	Metadata          map[string]any  `json:"metadata,omitempty"`
}

// EffectiveScopeType returns the explicit scope type, or infers it from
// ProjectID for memory values constructed by older callers.
func (m *Memory) EffectiveScopeType() ScopeType {
	if m == nil {
		return ""
	}
	if m.ScopeType.Valid() {
		return m.ScopeType
	}
	if m.ProjectID != "" {
		return ScopeProject
	}
	return ScopePersonal
}

// ChangeType describes why a new memory version was created.
type ChangeType string

// MemoryVersion is an immutable snapshot of a memory's content at a point in
// time (docs 04 §3.2, docs 06 §4.2).
type MemoryVersion struct {
	ID              ID
	MemoryID        ID
	VersionNo       int
	Content         string
	CognitiveType   CognitiveType
	ContentCategory ContentCategory
	Confidence      float64
	Importance      float64
	Status          LifecycleStatus
	ChangeType      ChangeType
	ChangeReason    string
	SourceID        ID
	CreatedAt       time.Time
	CreatedBy       string
}

// SourceType classifies where a memory's evidence came from.
type SourceType string

// Source records the origin and evidence pointer for a memory (docs 04 §3.3,
// docs 06 §4.3). Raw conversation content is not copied by default; source_ref
// points at the originating location.
type Source struct {
	ID                 ID
	SourceType         SourceType
	SourceRef          string
	SourceEventID      ID
	Actor              string
	EventAt            *time.Time
	EvidencePointer    string
	TrustLevel         float64
	RawContentRetained bool
	Metadata           map[string]any
	CreatedAt          time.Time
}

// ProcessingStatus is the state of an ingested event's processing pipeline.
type ProcessingStatus string

// EventScope identifies the namespace in which an idempotency key is unique.
// Empty dimensions are valid and participate in the scope comparison.
type EventScope struct {
	ScopeType ScopeType
	AgentID   string
	ProjectID string
	EventType string
}

// Event is a normalized agent event envelope (docs 04 §3.4, docs 06 §4.5).
// The raw payload is not retained by default; payload_hash + source_ref still
// support duplicate detection and provenance.
type Event struct {
	ID               ID
	ScopeType        ScopeType
	AgentID          string
	ProjectID        string
	EventType        string
	SourceRef        string
	IdempotencyKey   string
	PayloadHash      string
	OccurredAt       time.Time
	ReceivedAt       time.Time
	ProcessingStatus ProcessingStatus
	Metadata         map[string]any
}

// JobStatus is the state of a background job.
type JobStatus string

const (
	JobPending    JobStatus = "pending"
	JobProcessing JobStatus = "processing"
	JobSucceeded  JobStatus = "succeeded"
	JobRetrying   JobStatus = "retrying"
	JobFailed     JobStatus = "failed"
	JobCancelled  JobStatus = "cancelled"
)

// Job is a background processing task (docs 06 §4.10).
type Job struct {
	ID             ID
	JobType        string
	IdempotencyKey string
	Status         JobStatus
	Payload        map[string]any
	AttemptCount   int
	MaxAttempts    int
	AvailableAt    time.Time
	LockedAt       *time.Time // also serves as the lease-until timestamp
	LastError      string
	WorkerID       string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
