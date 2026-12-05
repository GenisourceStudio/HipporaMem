package app

import (
	"context"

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

// DeindexMemory removes a memory's vector.
func (vi *VectorIndexer) DeindexMemory(ctx context.Context, id domain.ID) error {
	return vi.index.Delete(ctx, id)
}
