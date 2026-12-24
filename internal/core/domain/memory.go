package domain

import (
	"errors"
	"math"
	"fmt"
	"time"
)

type MemoryID string

type ScopeType string

const (
	ScopePersonal ScopeType = "personal"
	ScopeProject ScopeType = "project"
	ScopeAgentPrivate ScopeType = "agent_private"
)

type Scope struct {
	Type ScopeType
	ID string
}

func (s Scope) Validate() error {
	switch s.Type {
	case ScopePersonal:
		if s.ID != "" { return errors.New("personal scope must not have an ID") }
	case ScopeProject, ScopeAgentPrivate:
		if s.ID == "" { return fmt.Errorf("%s scope requires an ID", s.Type) }
	default:
		return fmt.Errorf("unsupported scope type %q", s.Type)
	}
	return nil
}

type MemoryStatus string

const (
	// MemoryCandidate is a freshly extracted Memory awaiting promotion.
	MemoryStatusCandidate MemoryStatus = "candidate"
	// MemoryPendingReview awaits a human/automation review decision.
	MemoryStatusPendingReview MemoryStatus = "pending_review"
	MemoryActive MemoryStatus = "active"
	// MemorySuperseded was replaced by a newer fact.
	MemoryStatusSuperseded MemoryStatus = "superseded"
	MemoryArchived MemoryStatus = "archived"
	// MemoryExpired passed its valid_until window.
	MemoryStatusExpired MemoryStatus = "expired"
	MemoryDeleted MemoryStatus = "deleted"
)

type Memory struct {
	ID MemoryID
	Type string
	Content string
	Scope Scope
	Importance float64
	Confidence float64
	Status MemoryStatus
	Tags []string
	Entities []string
	Metadata map[string]string
	SourceRef string
	SourceRefs []string
	// SourceRecordID links to the stored RawRecord (dual-layer storage); empty
	// for Memories created before raw records or without a source record.
	SourceRecordID string
	AccessCount int64
	LastAccessedAt *time.Time
	// ValidFrom/ValidUntil bound the factual validity window (valid time).
	// Nil means open-ended. They are distinct from CreatedAt/UpdatedAt
	// (system time) and drive the RetrievalInput.AsOf point-in-time filter.
	ValidFrom *time.Time
	ValidUntil *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
}

// CanonicalSourceRefs returns stable, non-empty, de-duplicated source references.
// SourceRef remains first for callers that still rely on the primary source.
func (m Memory) CanonicalSourceRefs() []string {
	values := make([]string, 0, len(m.SourceRefs)+1)
	values = append(values, m.SourceRef)
	values = append(values, m.SourceRefs...)
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" { continue }
		if _, exists := seen[value]; exists { continue }
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (m Memory) Validate() error {
	if m.ID == "" { return errors.New("memory ID is required") }
	if m.Type == "" { return errors.New("memory type is required") }
	if m.Content == "" { return errors.New("memory content is required") }
	if err := m.Scope.Validate(); err != nil { return fmt.Errorf("invalid memory scope: %w", err) }
	if math.IsNaN(m.Importance) || math.IsInf(m.Importance, 0) || m.Importance < 0 || m.Importance > 1 { return errors.New("importance must be within [0,1]") }
	if math.IsNaN(m.Confidence) || math.IsInf(m.Confidence, 0) || m.Confidence < 0 || m.Confidence > 1 { return errors.New("confidence must be within [0,1]") }
	switch m.Status {
	case MemoryStatusCandidate, MemoryStatusPendingReview, MemoryActive, MemoryStatusSuperseded, MemoryArchived, MemoryStatusExpired, MemoryDeleted:
	default:
		return fmt.Errorf("unsupported memory status %q", m.Status)
	}
	return nil
}

func (s MemoryStatus) CanTransitionTo(target MemoryStatus) bool {
	switch s {
	case MemoryStatusCandidate:
		return target == MemoryStatusCandidate || target == MemoryStatusPendingReview || target == MemoryActive || target == MemoryDeleted
	case MemoryStatusPendingReview:
		return target == MemoryStatusPendingReview || target == MemoryActive || target == MemoryDeleted
	case MemoryActive:
		return target == MemoryActive || target == MemoryArchived || target == MemoryStatusSuperseded || target == MemoryStatusExpired || target == MemoryDeleted
	case MemoryStatusSuperseded:
		return target == MemoryStatusSuperseded || target == MemoryArchived || target == MemoryActive || target == MemoryDeleted
	case MemoryArchived:
		return target == MemoryArchived || target == MemoryActive || target == MemoryDeleted
	case MemoryStatusExpired:
		return target == MemoryStatusExpired || target == MemoryActive || target == MemoryArchived || target == MemoryDeleted
	case MemoryDeleted:
		return false
	default:
		return false
	}
}
