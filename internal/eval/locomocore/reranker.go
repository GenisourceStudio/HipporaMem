package locomocore

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// VectorCosineReranker implements ports.MemoryReranker by re-embedding the
// query and ranking candidates by cosine similarity against the Memory content.
//
// It is the Core-side counterpart of the legacy harness's "rerank by raw
// similarity": Core's RRF fusion exposes rank-based scores only, so a reranker
// must recompute a raw similarity itself. It must return every candidate ID
// exactly once (the Core contract); ties keep the incoming order.
type VectorCosineReranker struct {
	embedder ports.VectorEmbedder
}

func NewVectorCosineReranker(embedder ports.VectorEmbedder) (*VectorCosineReranker, error) {
	if embedder == nil {
		return nil, errors.New("VectorEmbedder is required for the cosine reranker")
	}
	return &VectorCosineReranker{embedder: embedder}, nil
}

func (r *VectorCosineReranker) Rerank(ctx context.Context, query string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	if r == nil || r.embedder == nil {
		return nil, errors.New("VectorCosineReranker is not configured")
	}
	if len(candidates) == 0 {
		return []domain.MemoryID{}, nil
	}
	qv, err := r.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("embed rerank query: %w", err)
	}
	type scored struct {
		id    domain.MemoryID
		score float64
		index int
	}
	out := make([]scored, 0, len(candidates))
	for i, m := range candidates {
		cv, err := r.embedder.Embed(ctx, m.Content)
		if err != nil {
			return nil, fmt.Errorf("embed candidate %s for rerank: %w", m.ID, err)
		}
		score := qv.Similarity(cv)
		out = append(out, scored{id: m.ID, score: score, index: i})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].index < out[j].index
	})
	ids := make([]domain.MemoryID, 0, len(out))
	for _, s := range out {
		ids = append(ids, s.id)
	}
	return ids, nil
}

var _ ports.MemoryReranker = (*VectorCosineReranker)(nil)
