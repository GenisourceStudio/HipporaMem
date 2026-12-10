package ports

import (
	"context"
	"errors"

	core "hippora/internal/core/domain"
)

// MatchRequest asks for a bounded set of existing memories in one exact Scope.
// Implementations may delegate to Core Retrieval (FTS5, Vector, or RRF), but
// must not broaden the requested Scope.
type MatchRequest struct {
	Candidate core.MemoryCandidate
	Scope     core.Scope
	Limit     int
}

// Matcher retrieves possible consolidation targets. It is a candidate
// generator, not a duplicate detector or an authorization boundary.
type Matcher interface {
	FindSimilar(context.Context, MatchRequest) ([]core.Memory, error)
}

// AdjudicationRequest contains the candidate and the bounded memories returned
// by Matcher. The caller must ensure all memories belong to the requested Scope.
type AdjudicationRequest struct {
	Candidate core.MemoryCandidate
	Scope     core.Scope
	Candidates []core.Memory
}

// Adjudicator classifies the relationship between a new candidate and the
// supplied memories. Implementations may use an LLM, rules, or a hybrid.
type Adjudicator interface {
	Adjudicate(context.Context, AdjudicationRequest) (Decision, error)
}

// Decision is kept as a type alias so ports expose the domain contract without
// introducing another representation.
type Decision = consolidationDecision

var ErrNotImplemented = errors.New("consolidation port is not implemented")
