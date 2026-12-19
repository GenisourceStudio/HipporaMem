package sqlitecore

import (
	"context"
	"fmt"
)

// FTSRebuildResult reports a full memory_fts rebuild.
type FTSRebuildResult struct {
	Before  int `json:"before"` // FTS rows before the rebuild
	After   int `json:"after"`  // FTS rows after the rebuild
	Removed int `json:"removed"`
	Added   int `json:"added"`
}

// RebuildFTS reconstructs the derived memory_fts index from canonical
// memories: it wipes memory_fts and re-inserts one row per non-deleted
// Memory (content + tags_json + entities_json). This is the repair path for
// FTS drift (INF-004); the sqlite triggers keep it in sync on normal writes.
// Deleted Memories are never re-added ("deleted data does not resurrect").
func RebuildFTS(ctx context.Context, store *Store) (FTSRebuildResult, error) {
	if store == nil {
		return FTSRebuildResult{}, fmt.Errorf("core store is required")
	}
	db := store.db
	var result FTSRebuildResult
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_fts").Scan(&result.Before); err != nil {
		return result, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM memory_fts"); err != nil {
		_ = tx.Rollback()
		return result, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memory_fts(memory_id, content, tags, entities)
		SELECT id, content, tags_json, entities_json FROM memories WHERE status <> 'deleted'`); err != nil {
		_ = tx.Rollback()
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_fts").Scan(&result.After); err != nil {
		return result, err
	}
	if result.Before > result.After {
		result.Removed = result.Before - result.After
	} else {
		result.Added = result.After - result.Before
	}
	return result, nil
}
