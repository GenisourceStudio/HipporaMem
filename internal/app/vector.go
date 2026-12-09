package app

import (
	"context"
	"errors"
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
	_, err := vi.indexMemory(ctx, m)
	return err
}

// indexMemory embeds and writes a vector, using a version guard when the
// concrete index supports it. A false result means the supplied memory
// snapshot became stale while embedding was in progress.
func (vi *VectorIndexer) indexMemory(ctx context.Context, m *domain.Memory) (bool, error) {
	vec, err := vi.embedder.Embed(ctx, m.Content)
	if err != nil {
		return false, err
	}
	if versioned, ok := vi.index.(storage.VersionedVectorIndex); ok {
		return versioned.PutIfCurrent(ctx, m.ID, m.CurrentVersion, vec)
	}
	return true, vi.index.Put(ctx, m.ID, vec)
}


// Rebuild reconciles the vector index with canonical memories. Persistent
// indexes that record the source memory version only re-embed missing or stale
// vectors; legacy rows without version metadata are refreshed once.
func (vi *VectorIndexer) Rebuild(ctx context.Context, store storage.Store) (int, error) {
	results, err := store.Memories().List(ctx, domain.SearchFilter{}, nil, int(^uint(0)>>1))
	if err != nil {
		return 0, fmt.Errorf("list memories for vector rebuild: %w", err)
	}

	indexed := 0
	for _, result := range results {
		if result.Memory == nil || result.Memory.Status == domain.StatusDeleted || result.Memory.Status == domain.StatusRejected {
			continue
		}

		memory := result.Memory
		versionLookup, canCheckVersion := vi.index.(storage.VectorIndexVersionLookup)
		for attempt := 0; attempt < 3; attempt++ {
			// Persistent indexes can skip a vector that already represents this
			// exact memory version. This avoids repeating all embedding calls
			// whenever another local Agent process starts against the same DB.
			if canCheckVersion {
				current, err := versionLookup.HasVersion(ctx, memory.ID, memory.CurrentVersion)
				if err != nil {
					return indexed, fmt.Errorf("check vector version for memory %s: %w", memory.ID, err)
				}
				if current {
					break
				}
			}
			applied, err := vi.indexMemory(ctx, memory)
			if err != nil {
				return indexed, fmt.Errorf("index memory %s: %w", memory.ID, err)
			}
			if applied {
				indexed++
				break
			}

			// The canonical memory changed while the embedding was being
			// generated. Reload and retry rather than writing the stale vector.
			latest, err := store.Memories().Get(ctx, memory.ID)
			if err != nil {
				var notFound *storage.ErrNotFound
				if errors.As(err, &notFound) {
					if deleteErr := vi.DeindexMemory(ctx, memory.ID); deleteErr != nil {
						return indexed, fmt.Errorf("remove vector for missing memory %s: %w", memory.ID, deleteErr)
					}
					break
				}
				return indexed, fmt.Errorf("reload changed memory %s: %w", memory.ID, err)
			}
			if latest.Status == domain.StatusDeleted || latest.Status == domain.StatusRejected {
				if err := vi.DeindexMemory(ctx, memory.ID); err != nil {
					return indexed, fmt.Errorf("remove vector for deleted memory %s: %w", memory.ID, err)
				}
				break
			}
			memory = latest
			if attempt == 2 {
				return indexed, fmt.Errorf("memory %s changed repeatedly during vector rebuild", memory.ID)
			}
		}
	}
	if cleaner, ok := vi.index.(storage.VectorIndexCleaner); ok {
		if _, err := cleaner.PruneUnsearchable(ctx); err != nil {
			return indexed, fmt.Errorf("prune unsearchable vector rows: %w", err)
		}
	}
	return indexed, nil
}

// DeindexMemory removes a memory's vector.
func (vi *VectorIndexer) DeindexMemory(ctx context.Context, id domain.ID) error {
	return vi.index.Delete(ctx, id)
}
