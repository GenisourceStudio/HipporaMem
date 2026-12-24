// Package coreretrieval adapts the Core Retrieval Service to the
// Consolidation Matcher port.
package coreretrieval

import (
	"context"
	"errors"
	"fmt"

	coreapp "hippora/internal/core/application"
	core "hippora/internal/core/domain"
	consolidationports "hippora/internal/consolidation/ports"
)

const maxMatchLimit = 50

// Retriever is the narrow Core Retrieval capability required by Matcher.
type Retriever interface {
	Search(context.Context, coreapp.RetrievalInput) (coreapp.RetrievalResult, error)
}

type Matcher struct {
	retriever Retriever
}

var _ consolidationports.Matcher = (*Matcher)(nil)

func NewMatcher(retriever Retriever) (*Matcher, error) {
	if retriever == nil {
		return nil, errors.New("Core Retrieval service is required")
	}
	return &Matcher{retriever: retriever}, nil
}

// FindSimilar uses the configured FTS5 / optional Vector / RRF routes to
// generate a bounded candidate set. It deliberately disables graph expansion:
// relation neighbors are not direct semantic matches for consolidation.
func (m *Matcher) FindSimilar(ctx context.Context, request consolidationports.MatchRequest) ([]core.Memory, error) {
	if m == nil || m.retriever == nil {
		return nil, errors.New("Core Retrieval service is not configured")
	}
	if err := request.Candidate.Validate(); err != nil {
		return nil, fmt.Errorf("invalid consolidation candidate: %w", err)
	}
	if err := request.Scope.Validate(); err != nil {
		return nil, fmt.Errorf("invalid consolidation scope: %w", err)
	}
	if request.Limit <= 0 || request.Limit > maxMatchLimit {
		return nil, fmt.Errorf("match limit must be within [1,%d]", maxMatchLimit)
	}

	result, err := m.retriever.Search(ctx, coreapp.RetrievalInput{
		Query: request.Candidate.Content,
		VisibleScopes: []core.Scope{request.Scope},
		IncludeArchived: false,
		TopK: request.Limit,
		CandidateLimit: request.Limit * 5,
		DisableGraphExpansion: true,
	})
	if err != nil {
		return nil, fmt.Errorf("Core Retrieval for consolidation matching: %w", err)
	}

	memories := make([]core.Memory, 0, request.Limit)
	seen := make(map[core.MemoryID]struct{}, request.Limit)
	for _, item := range result.Items {
		memory := item.Memory
		// Treat the retrieval result as untrusted input at this boundary too.
		if memory.Scope != request.Scope || memory.Status != core.MemoryActive || memory.ID == "" {
			continue
		}
		if _, exists := seen[memory.ID]; exists {
			continue
		}
		seen[memory.ID] = struct{}{}
		memories = append(memories, memory)
		if len(memories) == request.Limit {
			break
		}
	}
	return memories, nil
}
