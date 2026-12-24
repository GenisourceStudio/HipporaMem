package sqlitecore

import (
	"context"
	"fmt"
	"time"

	"hippora/internal/core/domain"
)

// ExportMemories returns canonical memories ordered by ID, paginated by
// afterID (exclusive), for data portability (INF-010). includeDeleted is
// optional and false by default at the CLI.
func ExportMemories(ctx context.Context, store *Store, afterID domain.MemoryID, limit int, includeDeleted bool) ([]domain.Memory, error) {
	if store == nil {
		return nil, fmt.Errorf("core store is required")
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	statusClause := "status IN ('active','archived')"
	if includeDeleted {
		statusClause = "status IN ('active','archived','deleted')"
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id, memory_type, content, scope_type, scope_id,
		importance, confidence, status, tags_json, entities_json, metadata_json, source_ref, source_refs_json,
		access_count, last_accessed_at, valid_from, valid_until, source_record_id, created_at, updated_at, deleted_at
		FROM memories WHERE id > ? AND `+statusClause+` ORDER BY id LIMIT ?`, string(afterID), limit)
	if err != nil {
		return nil, fmt.Errorf("list memories for export: %w", err)
	}
	defer rows.Close()
	out := make([]domain.Memory, 0)
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ExportRelations returns all memory relations ordered by ID (for portability).
func ExportRelations(ctx context.Context, store *Store) ([]domain.MemoryRelation, error) {
	if store == nil {
		return nil, fmt.Errorf("core store is required")
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id, source_memory_id, target_memory_id, relation_type, weight, metadata_json, created_at
		FROM memory_relations ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list relations for export: %w", err)
	}
	defer rows.Close()
	out := make([]domain.MemoryRelation, 0)
	for rows.Next() {
		rel, err := scanRelation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

type relationRowScanner interface{ Scan(...any) error }

func scanRelation(row relationRowScanner) (domain.MemoryRelation, error) {
	var item domain.MemoryRelation
	var relationID, fromID, toID, relationType, createdAt string
	var metadataJSON []byte
	if err := row.Scan(&relationID, &fromID, &toID, &relationType, &item.Weight, &metadataJSON, &createdAt); err != nil {
		return domain.MemoryRelation{}, fmt.Errorf("scan memory relation: %w", err)
	}
	item.ID = domain.RelationID(relationID)
	item.From = domain.MemoryID(fromID)
	item.To = domain.MemoryID(toID)
	item.Type = domain.RelationType(relationType)
	var err error
	if item.Metadata, err = decodeStringMap(metadataJSON); err != nil {
		return domain.MemoryRelation{}, err
	}
	item.CreatedAt, err = time.Parse(timestampLayout, createdAt)
	if err != nil {
		return domain.MemoryRelation{}, fmt.Errorf("parse relation created_at: %w", err)
	}
	return item, nil
}
