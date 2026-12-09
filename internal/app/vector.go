package app

import (
	"context"
	"fmt"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// VectorIndexer maintains the vector index in sync with canonical memories.
// Write paths (create/delete) call Index/Deindex so the vector route always
// reflects current memory state (docs 06 §4.11, docs 07 §6.3).
type VectorIndexer struct {
	embedder storage.Embedder
	index    storage.VectorIndex
}

// NewVectorIndexer builds a VectorIndexer.
func NewVectorIndexer(embedder storage.Embedder, index storage.VectorIndex) *VectorIndexer {
	return &VectorIndexer{embedder: embedder, index: index}
}

// IndexMemory embeds a memory's content and stores its vector.
func (vi *VectorIndexer) IndexMemory(ctx context.Context, m *domain.Memory) error {
	vec, err := vi.embedder.Embed(ctx, m.Content)
	if err != nil {
		return err
	}
	return vi.index.Put(ctx, m.ID, vec)
}


// Rebuild reconstructs the process-local vector index from canonical SQLite
// memories. This is required because the built-in vector indexes are in-memory
// and are intentionally not authoritative storage.
func (vi *VectorIndexer) Rebuild(ctx context.Context, store storage.Store) (int, error) {
	results, err := store.Memories().List(ctx, domain.SearchFilter{}, nil, int(^uint(0)>>1))
	if err != nil {
		return 0, fmt.Errorf("list memories for vector rebuild: %w", err)
	}

	indexed := 0
	for _, result := range results {
		if result.Memory == nil || result.Memory.Status == domain.StatusDeleted {
			continue
		}
		if lookup, ok := vi.index.(storage.VectorIndexLookup); ok {
			exists, err := lookup.Has(ctx, result.Memory.ID)
			if err != nil {
				return indexed, fmt.Errorf("check vector for memory %s: %w", result.Memory.ID, err)
			}
			if exists {
				continue
			}
		}
		if err := vi.IndexMemory(ctx, result.Memory); err != nil {
			return indexed, fmt.Errorf("index memory %s: %w", result.Memory.ID, err)
		}
		indexed++
	}
	return indexed, nil
}

// DeindexMemory removes a memory's vector.
func (vi *VectorIndexer) DeindexMemory(ctx context.Context, id domain.ID) error {
	return vi.index.Delete(ctx, id)
}
