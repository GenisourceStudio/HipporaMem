// Package vectorreranker provides a Core MemoryReranker Provider that orders
// an already-authorized candidate set by cosine similarity between the query
// and each Memory's content.
//
// It is the concrete Provider behind the optional ports.MemoryReranker seam:
// the Core Retrieval Service runs it after RRF fusion + bounded graph
// expansion and before top-K truncation / context assembly. It must never add
// candidates or widen visibility — the Core re-validates its output.
package vectorreranker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// Options configures the cosine reranker.
type Options struct {
	// Timeout bounds one Rerank call (embedding query + candidates). Zero uses
	// the default 30s.
	Timeout time.Duration
}

// CosineReranker implements ports.MemoryReranker using a Core VectorEmbedder.
type CosineReranker struct {
	embedder ports.VectorEmbedder
	timeout  time.Duration
}

// New builds a CosineReranker. The embedder must expose a non-empty model ID
// (same identity checked by the Core Vector Route).
func New(embedder ports.VectorEmbedder, opts Options) (*CosineReranker, error) {
	if embedder == nil {
		return nil, errors.New("VectorEmbedder is required for the vector reranker")
	}
	if embedder.ID() == "" {
		return nil, errors.New("VectorEmbedder model ID is required for the vector reranker")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &CosineReranker{embedder: embedder, timeout: timeout}, nil
}

// Rerank returns every supplied candidate ID exactly once, ordered by cosine
// similarity of the query embedding to the candidate content embedding. Ties
// keep the incoming order. Embedding errors (including timeout) are returned
// to the caller — Core turns them into a retrieval error rather than silently
// keeping an unchanged order.
func (r *CosineReranker) Rerank(ctx context.Context, query string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	if r == nil || r.embedder == nil {
		return nil, errors.New("vector reranker is not configured")
	}
	if len(candidates) == 0 {
		return []domain.MemoryID{}, nil
	}
	if r.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.timeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("vector reranker: %w", err)
	}
	queryVector, err := r.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("vector reranker: embed query: %w", err)
	}
	type scored struct {
		id    domain.MemoryID
		score float64
		order int
	}
	scoredCandidates := make([]scored, 0, len(candidates))
	seen := make(map[domain.MemoryID]bool, len(candidates))
	for i, candidate := range candidates {
		if seen[candidate.ID] {
			return nil, fmt.Errorf("vector reranker: duplicate candidate ID %q", candidate.ID)
		}
		seen[candidate.ID] = true
		contentVector, err := r.embedder.Embed(ctx, candidate.Content)
		if err != nil {
			return nil, fmt.Errorf("vector reranker: embed candidate %q: %w", candidate.ID, err)
		}
		score := queryVector.Similarity(contentVector)
		scoredCandidates = append(scoredCandidates, scored{id: candidate.ID, score: score, order: i})
	}
	sort.SliceStable(scoredCandidates, func(i, j int) bool {
		if scoredCandidates[i].score != scoredCandidates[j].score {
			return scoredCandidates[i].score > scoredCandidates[j].score
		}
		return scoredCandidates[i].order < scoredCandidates[j].order
	})
	ordered := make([]domain.MemoryID, 0, len(scoredCandidates))
	for _, s := range scoredCandidates {
		ordered = append(ordered, s.id)
	}
	return ordered, nil
}

var _ ports.MemoryReranker = (*CosineReranker)(nil)
