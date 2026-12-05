package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"hippora/internal/domain"
)

type relationRepo struct{ db *sql.DB }

func (r *relationRepo) Create(ctx context.Context, rel *domain.Relation) error {
	meta, err := marshalMetadata(rel.Metadata)
	if err != nil {
		return fmt.Errorf("marshal relation metadata: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO relations (
			id, owner_id, tenant_id, from_object_id, from_object_type,
			to_object_id, to_object_type, relation_type, confidence,
			source_id, metadata_json, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		rel.ID.String(), rel.OwnerID, rel.TenantID, rel.FromObjectID.String(), rel.FromObjectType,
		rel.ToObjectID.String(), rel.ToObjectType, rel.RelationType, rel.Confidence,
		rel.SourceID.String(), meta, nowISO(),
	)
	if err != nil {
		return fmt.Errorf("insert relation: %w", err)
	}
	return nil
}

func (r *relationRepo) LinkMemoryEntity(ctx context.Context, memoryID, entityID domain.ID, role string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO memory_entities (memory_id, entity_id, role, created_at)
		VALUES (?,?,?,?)`,
		memoryID.String(), entityID.String(), role, nowISO(),
	)
	if err != nil {
		return fmt.Errorf("link memory entity: %w", err)
	}
	return nil
}

func (r *relationRepo) ListEntityMemories(ctx context.Context, entityID domain.ID, limit int) ([]domain.ID, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT memory_id FROM memory_entities WHERE entity_id = ? ORDER BY created_at DESC LIMIT ?`,
		entityID.String(), limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list entity memories: %w", err)
	}
	defer rows.Close()

	var out []domain.ID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, domain.ID(id))
	}
	return out, rows.Err()
}
