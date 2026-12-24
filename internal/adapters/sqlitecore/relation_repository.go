package sqlitecore

import (
	"context"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type relationRepository struct { q sqlExecutor }

func (r *relationRepository) CreateRelation(ctx context.Context, relation domain.MemoryRelation) error {
	normalized, err := relation.Canonicalized()
	if err != nil { return fmt.Errorf("normalize memory relation: %w", err) }
	relation = normalized
	if err := relation.Validate(); err != nil { return fmt.Errorf("validate relation: %w", err) }
	metadata, err := marshalStringMap(relation.Metadata)
	if err != nil { return fmt.Errorf("encode relation metadata: %w", err) }
	created := relation.CreatedAt
	if created.IsZero() { created = time.Now().UTC() }
	_, err = r.q.ExecContext(ctx, `INSERT INTO memory_relations(
		id, source_memory_id, target_memory_id, relation_type, weight, metadata_json, created_at
	) VALUES(?,?,?,?,?,?,?)`,
		string(relation.ID), string(relation.From), string(relation.To), string(relation.Type),
		relation.Weight, string(metadata), formatTime(created))
	if err != nil { return fmt.Errorf("insert memory relation: %w", err) }
	return nil
}


func (r *relationRepository) GetRelation(ctx context.Context, id domain.RelationID) (domain.MemoryRelation, error) {
	var relation domain.MemoryRelation
	var relationID, fromID, toID, relationType, createdAt string
	var metadataJSON []byte
	err := r.q.QueryRowContext(ctx, `SELECT id, source_memory_id, target_memory_id,
		relation_type, weight, metadata_json, created_at
		FROM memory_relations WHERE id=?`, string(id)).Scan(
		&relationID, &fromID, &toID, &relationType, &relation.Weight, &metadataJSON, &createdAt)
	if err != nil {
		if isNoRows(err) { return domain.MemoryRelation{}, notFound("memory relation") }
		return domain.MemoryRelation{}, fmt.Errorf("get memory relation: %w", err)
	}
	relation.ID = domain.RelationID(relationID)
	relation.From = domain.MemoryID(fromID)
	relation.To = domain.MemoryID(toID)
	relation.Type = domain.RelationType(relationType)
	if relation.Metadata, err = decodeStringMap(metadataJSON); err != nil { return domain.MemoryRelation{}, err }
	relation.CreatedAt, err = time.Parse(timestampLayout, createdAt)
	if err != nil { return domain.MemoryRelation{}, fmt.Errorf("parse relation created_at: %w", err) }
	return relation, nil
}

func (r *relationRepository) ListRelationsFrom(ctx context.Context, id domain.MemoryID, limit int) ([]domain.MemoryRelation, error) {
	return r.list(ctx, "source_memory_id", id, limit)
}

func (r *relationRepository) ListRelationsTo(ctx context.Context, id domain.MemoryID, limit int) ([]domain.MemoryRelation, error) {
	return r.list(ctx, "target_memory_id", id, limit)
}

func (r *relationRepository) list(ctx context.Context, column string, id domain.MemoryID, limit int) ([]domain.MemoryRelation, error) {
	if limit <= 0 { limit = 50 }
	// column is selected exclusively by the two internal methods above.
	query := `SELECT id, source_memory_id, target_memory_id, relation_type, weight,
		metadata_json, created_at FROM memory_relations WHERE ` + column + `=? ORDER BY created_at DESC, id LIMIT ?`
	rows, err := r.q.QueryContext(ctx, query, string(id), limit)
	if err != nil { return nil, fmt.Errorf("list memory relations: %w", err) }
	defer rows.Close()
	out := make([]domain.MemoryRelation, 0)
	for rows.Next() {
		var item domain.MemoryRelation
		var relationID, fromID, toID, relationType, createdAt string
		var metadataJSON []byte
		if err := rows.Scan(&relationID, &fromID, &toID, &relationType, &item.Weight, &metadataJSON, &createdAt); err != nil {
			return nil, fmt.Errorf("scan memory relation: %w", err)
		}
		item.ID = domain.RelationID(relationID)
		item.From = domain.MemoryID(fromID)
		item.To = domain.MemoryID(toID)
		item.Type = domain.RelationType(relationType)
		if item.Metadata, err = decodeStringMap(metadataJSON); err != nil { return nil, err }
		item.CreatedAt, err = time.Parse(timestampLayout, createdAt)
		if err != nil { return nil, fmt.Errorf("parse relation created_at: %w", err) }
		out = append(out, item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate memory relations: %w", err) }
	return out, nil
}

var _ ports.RelationRepository = (*relationRepository)(nil)

// UpdateRelation updates an existing relation's weight and metadata by id.
func (r *relationRepository) UpdateRelation(ctx context.Context, relation domain.MemoryRelation) error {
	if relation.ID == "" { return fmt.Errorf("relation id is required") }
	if err := relation.Validate(); err != nil { return fmt.Errorf("validate relation: %w", err) }
	metadata, err := marshalStringMap(relation.Metadata)
	if err != nil { return fmt.Errorf("encode relation metadata: %w", err) }
	res, err := r.q.ExecContext(ctx, `UPDATE memory_relations SET weight=?, metadata_json=? WHERE id=?`,
		relation.Weight, string(metadata), string(relation.ID))
	if err != nil { return fmt.Errorf("update memory relation: %w", err) }
	if n, _ := res.RowsAffected(); n == 0 { return notFound("memory relation") }
	return nil
}

// DeleteRelation deletes one relation by id.
func (r *relationRepository) DeleteRelation(ctx context.Context, id domain.RelationID) error {
	res, err := r.q.ExecContext(ctx, `DELETE FROM memory_relations WHERE id=?`, string(id))
	if err != nil { return fmt.Errorf("delete memory relation: %w", err) }
	if n, _ := res.RowsAffected(); n == 0 { return notFound("memory relation") }
	return nil
}

// ListRelationsByType lists relations of one type (bounded), ordered by id.
func (r *relationRepository) ListRelationsByType(ctx context.Context, kind domain.RelationType, after domain.RelationID, limit int) ([]domain.MemoryRelation, error) {
	if limit <= 0 { limit = 200 }
	rows, err := r.q.QueryContext(ctx, `SELECT id, source_memory_id, target_memory_id, relation_type, weight, metadata_json, created_at
		FROM memory_relations WHERE relation_type=? AND id>? ORDER BY id LIMIT ?`, string(kind), string(after), limit)
	if err != nil { return nil, fmt.Errorf("list relations by type: %w", err) }
	defer rows.Close()
	out := make([]domain.MemoryRelation, 0)
	for rows.Next() {
		var rel domain.MemoryRelation
		var id, from, to, rtype, created string
		var metadataJSON []byte
		if err := rows.Scan(&id, &from, &to, &rtype, &rel.Weight, &metadataJSON, &created); err != nil { return nil, err }
		rel.ID = domain.RelationID(id); rel.From = domain.MemoryID(from); rel.To = domain.MemoryID(to); rel.Type = domain.RelationType(rtype)
		if rel.Metadata, err = decodeStringMap(metadataJSON); err != nil { return nil, err }
		rel.CreatedAt, _ = time.Parse(timestampLayout, created)
		out = append(out, rel)
	}
	return out, rows.Err()
}
