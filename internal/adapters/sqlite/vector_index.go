package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// vectorIndex stores embeddings in the same SQLite database as canonical
// memories. Unlike the experimental in-memory indexes, it is shared by every
// local HTTP/MCP process connected to the same personal memory database.
type vectorIndex struct {
	db      *sql.DB
	modelID string
	codec   storage.VectorCodec
}

// NewVectorIndex creates a persistent vector index for the supplied Embedder.
// The Embedder must also implement storage.VectorCodec.
func NewVectorIndex(db *sql.DB, embedder storage.Embedder) (storage.VectorIndex, error) {
	if readiness, ok := embedder.(interface{ IdentityReady() bool }); ok && !readiness.IdentityReady() {
		return nil, fmt.Errorf("embedding provider %q model identity is unresolved; initialize the provider before creating a vector index", embedder.ID())
	}
	codec, ok := embedder.(storage.VectorCodec)
	if !ok {
		return nil, fmt.Errorf("embedding provider %q does not support vector serialization", embedder.ID())
	}
	if embedder.ID() == "" {
		return nil, fmt.Errorf("embedding provider ID must not be empty")
	}
	return &vectorIndex{db: db, modelID: embedder.ID(), codec: codec}, nil
}

// Has reports whether this embedding model has already indexed the memory.
func (ix *vectorIndex) Has(ctx context.Context, memoryID domain.ID) (bool, error) {
	var exists int
	err := ix.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM memory_vectors
			WHERE memory_id = ? AND embedding_model = ?
		)`, memoryID.String(), ix.modelID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check stored memory vector: %w", err)
	}
	return exists == 1, nil
}

// HasVersion reports whether this model's stored vector was generated from
// the supplied canonical memory version.
func (ix *vectorIndex) HasVersion(ctx context.Context, memoryID domain.ID, version int) (bool, error) {
	// Version 0 is the sentinel for an unknown/legacy vector version. It must
	// never be treated as a valid match, even when the canonical row also has
	// current_version = 0, otherwise Rebuild would skip that vector forever.
	if version <= 0 {
		return false, nil
	}
	var exists int
	err := ix.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM memory_vectors
			WHERE memory_id = ? AND embedding_model = ? AND memory_version = ?
		)`, memoryID.String(), ix.modelID, version).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check stored vector version for memory %s: %w", memoryID, err)
	}
	return exists == 1, nil
}

// Put writes or replaces a memory vector for the configured embedding model.
func (ix *vectorIndex) Put(ctx context.Context, memoryID domain.ID, vector storage.Vector) error {
	encoded, err := ix.codec.MarshalVector(vector)
	if err != nil {
		return fmt.Errorf("encode vector for memory %s: %w", memoryID, err)
	}
	_, err = ix.db.ExecContext(ctx, `
		INSERT INTO memory_vectors (memory_id, embedding_model, vector_json, memory_version, updated_at)
		VALUES (?, ?, ?, 0, ?)
		ON CONFLICT(memory_id, embedding_model) DO UPDATE SET
			vector_json = excluded.vector_json,
			memory_version = 0,
			updated_at = excluded.updated_at`,
		memoryID.String(), ix.modelID, encoded, nowISO())
	if err != nil {
		return fmt.Errorf("store vector for memory %s: %w", memoryID, err)
	}
	return nil
}

// PutIfCurrent stores a vector only while the canonical memory still has
// the version used to generate it. The condition and upsert are one SQLite
// statement, so an older rebuild cannot overwrite a vector produced by a
// concurrent update in another local process.
func (ix *vectorIndex) PutIfCurrent(ctx context.Context, memoryID domain.ID, version int, vector storage.Vector) (bool, error) {
	encoded, err := ix.codec.MarshalVector(vector)
	if err != nil {
		return false, fmt.Errorf("encode vector for memory %s: %w", memoryID, err)
	}
	res, err := ix.db.ExecContext(ctx, `
		INSERT INTO memory_vectors (memory_id, embedding_model, vector_json, memory_version, updated_at)
		SELECT ?, ?, ?, ?, ?
		WHERE EXISTS (
			SELECT 1 FROM memories
			WHERE id = ? AND current_version = ? AND status NOT IN (?, ?)
		)
		ON CONFLICT(memory_id, embedding_model) DO UPDATE SET
			vector_json = excluded.vector_json,
			memory_version = excluded.memory_version,
			updated_at = excluded.updated_at`,
		memoryID.String(), ix.modelID, encoded, version, nowISO(),
		memoryID.String(), version, string(domain.StatusDeleted), string(domain.StatusRejected))
	if err != nil {
		return false, fmt.Errorf("store versioned vector for memory %s: %w", memoryID, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("check versioned vector write for memory %s: %w", memoryID, err)
	}
	return rows > 0, nil
}

// Delete removes vectors for the memory across embedding model versions.
func (ix *vectorIndex) Delete(ctx context.Context, memoryID domain.ID) error {
	if _, err := ix.db.ExecContext(ctx,
		`DELETE FROM memory_vectors WHERE memory_id = ?`, memoryID.String()); err != nil {
		return fmt.Errorf("delete vectors for memory %s: %w", memoryID, err)
	}
	return nil
}

// PruneUnsearchable removes vector rows whose canonical memory is missing
// or has a lifecycle state that can never be returned by retrieval. It spans
// all embedding model IDs because deleted/rejected memories are unavailable to
// every model namespace.
func (ix *vectorIndex) PruneUnsearchable(ctx context.Context) (int64, error) {
	res, err := ix.db.ExecContext(ctx, `
		DELETE FROM memory_vectors
		WHERE NOT EXISTS (
			SELECT 1 FROM memories m
			WHERE m.id = memory_vectors.memory_id
			  AND m.status NOT IN (?, ?)
		)`, string(domain.StatusDeleted), string(domain.StatusRejected))
	if err != nil {
		return 0, fmt.Errorf("prune unsearchable memory vectors: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count pruned memory vectors: %w", err)
	}
	return rows, nil
}

// Search performs an exact similarity scan over the vectors for this model.
// The current personal-memory edition targets a local database, where this
// avoids an external vector service and guarantees cross-process consistency.
func (ix *vectorIndex) Search(ctx context.Context, query storage.Vector, limit int, minSimilarity float64) ([]storage.VectorHit, error) {
	// Validate that the query vector belongs to this index's embedding space
	// before scanning. Similarity implementations may otherwise return zero
	// for an incompatible concrete vector type, silently producing no hits.
	if _, err := ix.codec.MarshalVector(query); err != nil {
		return nil, fmt.Errorf("query vector is incompatible with embedding model %q: %w", ix.modelID, err)
	}

	rows, err := ix.db.QueryContext(ctx, `
		SELECT memory_id, vector_json
		FROM memory_vectors
		WHERE embedding_model = ?`, ix.modelID)
	if err != nil {
		return nil, fmt.Errorf("query stored vectors: %w", err)
	}
	defer rows.Close()

	type scored struct {
		id    domain.ID
		score float64
	}
	results := make([]scored, 0)
	for rows.Next() {
		var id string
		var encoded []byte
		if err := rows.Scan(&id, &encoded); err != nil {
			return nil, fmt.Errorf("scan stored vector: %w", err)
		}
		vector, err := ix.codec.UnmarshalVector(encoded)
		if err != nil {
			return nil, fmt.Errorf("decode stored vector for memory %s: %w", id, err)
		}
		if queryDim, ok := query.(storage.DimensionalVector); ok {
			if storedDim, ok := vector.(storage.DimensionalVector); ok && storedDim.Dimension() != queryDim.Dimension() {
				return nil, fmt.Errorf(
					"vector dimension mismatch for memory %s under embedding model %q: stored=%d query=%d; rebuild the vector index",
					id, ix.modelID, storedDim.Dimension(), queryDim.Dimension(),
				)
			}
		}
		score := query.Similarity(vector)
		if score >= minSimilarity {
			results = append(results, scored{id: domain.ID(id), score: score})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read stored vectors: %w", err)
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].score == results[j].score {
			return results[i].id < results[j].id
		}
		return results[i].score > results[j].score
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}

	hits := make([]storage.VectorHit, len(results))
	for i, result := range results {
		hits[i] = storage.VectorHit{MemoryID: result.id, Similarity: result.score}
	}
	return hits, nil
}

// Close is a no-op because the index shares the Store's database handle.
func (ix *vectorIndex) Close() error { return nil }
