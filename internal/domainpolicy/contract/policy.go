// Package contract defines static Domain Policy interfaces. Policies customize
// how a domain uses Core Memory capabilities without implementing a second engine.
package contract

import (
	"hippora/internal/core/domain"
)

type EventContext struct {
	AgentID string
	SessionID string
	EventID string
	EventType string
	Actor string
	Content string
	SourceRef string
	Metadata map[string]string
}

type Policy interface {
	Name() string
	ShouldProcess(EventContext) bool
	ResolveScope(EventContext) (domain.Scope, error)
	ExtractionGuidance() string
	ValidateCandidate(domain.MemoryCandidate) error
}
