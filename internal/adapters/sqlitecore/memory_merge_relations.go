package sqlitecore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

const relationMergeBatchSize = 400

func (r *relationRepository) ListRelationsForMemories(ctx context.Context, ids []domain.MemoryID) ([]domain.MemoryRelation, error) {
	ids, err := uniqueMergeMemoryIDs(ids)
	if err != nil { return nil, err }
	byID := make(map[domain.RelationID]domain.MemoryRelation)
	for start := 0; start < len(ids); start += relationMergeBatchSize {
		end := start + relationMergeBatchSize
		if end > len(ids) { end = len(ids) }
		batch := ids[start:end]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		args := make([]any, 0, len(batch)*2)
		for _, id := range batch { args = append(args, string(id)) }
		for _, id := range batch { args = append(args, string(id)) }
		query := "SELECT id, source_memory_id, target_memory_id, relation_type, weight, metadata_json, created_at " +
			"FROM memory_relations WHERE source_memory_id IN (" + marks + ") OR target_memory_id IN (" + marks + ") " +
			"ORDER BY created_at ASC, id ASC"
		rows, queryErr := r.q.QueryContext(ctx, query, args...)
		if queryErr != nil { return nil, fmt.Errorf("list relations for Memory merge: %w", queryErr) }
		for rows.Next() {
			var relation domain.MemoryRelation
			var relationID, fromID, toID, relationType, createdAt string
			var metadataJSON []byte
			if scanErr := rows.Scan(&relationID, &fromID, &toID, &relationType, &relation.Weight, &metadataJSON, &createdAt); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan relation for Memory merge: %w", scanErr)
			}
			relation.ID = domain.RelationID(relationID)
			relation.From = domain.MemoryID(fromID)
			relation.To = domain.MemoryID(toID)
			relation.Type = domain.RelationType(relationType)
			if relation.Metadata, err = decodeStringMap(metadataJSON); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("decode relation metadata for Memory merge: %w", err)
			}
			relation.CreatedAt, err = time.Parse(timestampLayout, createdAt)
			if err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("parse relation created_at for Memory merge: %w", err)
			}
			byID[relation.ID] = relation
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate relations for Memory merge: %w", rowsErr)
		}
		if closeErr := rows.Close(); closeErr != nil {
			return nil, fmt.Errorf("close relation rows for Memory merge: %w", closeErr)
		}
	}
	out := make([]domain.MemoryRelation, 0, len(byID))
	for _, relation := range byID { out = append(out, relation) }
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) { return out[i].CreatedAt.Before(out[j].CreatedAt) }
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (r *relationRepository) DeleteRelationsForMemories(ctx context.Context, ids []domain.MemoryID) error {
	ids, err := uniqueMergeMemoryIDs(ids)
	if err != nil { return err }
	for start := 0; start < len(ids); start += relationMergeBatchSize {
		end := start + relationMergeBatchSize
		if end > len(ids) { end = len(ids) }
		batch := ids[start:end]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		args := make([]any, 0, len(batch)*2)
		for _, id := range batch { args = append(args, string(id)) }
		for _, id := range batch { args = append(args, string(id)) }
		query := "DELETE FROM memory_relations WHERE source_memory_id IN (" + marks + ") OR target_memory_id IN (" + marks + ")"
		if _, execErr := r.q.ExecContext(ctx, query, args...); execErr != nil {
			return fmt.Errorf("delete relations before Memory merge rewiring: %w", execErr)
		}
	}
	return nil
}

func uniqueMergeMemoryIDs(ids []domain.MemoryID) ([]domain.MemoryID, error) {
	seen := make(map[domain.MemoryID]struct{}, len(ids))
	out := make([]domain.MemoryID, 0, len(ids))
	for _, id := range ids {
		if id == "" { return nil, fmt.Errorf("Memory merge relation set contains an empty ID") }
		if _, exists := seen[id]; exists { continue }
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

var _ ports.MemoryMergeRelationRepository = (*relationRepository)(nil)
