package sqlitecore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type memoryRepository struct { q sqlExecutor }

func (r *memoryRepository) CreateMemory(ctx context.Context, memory domain.Memory) error {
	if err := memory.Validate(); err != nil { return fmt.Errorf("validate memory: %w", err) }
	tags, err := marshalStringSlice(memory.Tags)
	if err != nil { return fmt.Errorf("encode memory tags: %w", err) }
	entities, err := marshalStringSlice(memory.Entities)
	if err != nil { return fmt.Errorf("encode memory entities: %w", err) }
	metadata, err := marshalStringMap(memory.Metadata)
	if err != nil { return fmt.Errorf("encode memory metadata: %w", err) }
	sourceRefs, err := marshalStringSlice(memory.CanonicalSourceRefs())
	if err != nil { return fmt.Errorf("encode memory source refs: %w", err) }
	created, updated := normalizeCreatedAt(memory.CreatedAt, memory.UpdatedAt)
	var deleted any
	if memory.DeletedAt != nil { deleted = formatTime(*memory.DeletedAt) }
	if memory.Status == domain.MemoryDeleted && memory.DeletedAt == nil {
		deleted = formatTime(time.Now().UTC())
	}
	_, err = r.q.ExecContext(ctx, `INSERT INTO memories(
		id, memory_type, content, scope_type, scope_id, importance, confidence, status,
		tags_json, entities_json, metadata_json, source_ref, source_refs_json, access_count,
		last_accessed_at, valid_from, valid_until, source_record_id, created_at, updated_at, deleted_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		string(memory.ID), memory.Type, memory.Content, string(memory.Scope.Type), memory.Scope.ID,
		memory.Importance, memory.Confidence, string(memory.Status), string(tags), string(entities),
		string(metadata), memory.SourceRef, string(sourceRefs), memory.AccessCount, nullTime(memory.LastAccessedAt),
		nullTime(memory.ValidFrom), nullTime(memory.ValidUntil), nullString(memory.SourceRecordID),
		formatTime(created), formatTime(updated), deleted)
	if err != nil { return fmt.Errorf("insert memory: %w", err) }
	return nil
}

func (r *memoryRepository) GetMemory(ctx context.Context, id domain.MemoryID) (domain.Memory, error) {
	row := r.q.QueryRowContext(ctx, `SELECT id, memory_type, content, scope_type, scope_id,
		importance, confidence, status, tags_json, entities_json, metadata_json, source_ref, source_refs_json,
		access_count, last_accessed_at, valid_from, valid_until, source_record_id, created_at, updated_at, deleted_at
		FROM memories WHERE id=?`, string(id))
	return scanMemory(row)
}

func (r *memoryRepository) UpdateMemory(ctx context.Context, memory domain.Memory) error {
	if err := memory.Validate(); err != nil { return fmt.Errorf("validate memory: %w", err) }
	tags, err := marshalStringSlice(memory.Tags)
	if err != nil { return fmt.Errorf("encode memory tags: %w", err) }
	entities, err := marshalStringSlice(memory.Entities)
	if err != nil { return fmt.Errorf("encode memory entities: %w", err) }
	metadata, err := marshalStringMap(memory.Metadata)
	if err != nil { return fmt.Errorf("encode memory metadata: %w", err) }
	sourceRefs, err := marshalStringSlice(memory.CanonicalSourceRefs())
	if err != nil { return fmt.Errorf("encode memory source refs: %w", err) }
	created, updated := normalizeCreatedAt(memory.CreatedAt, memory.UpdatedAt)
	deleted := memory.DeletedAt
	if memory.Status == domain.MemoryDeleted && deleted == nil {
		now := time.Now().UTC()
		deleted = &now
	}
	res, err := r.q.ExecContext(ctx, `UPDATE memories SET
		memory_type=?, content=?, scope_type=?, scope_id=?, importance=?, confidence=?, status=?,
		tags_json=?, entities_json=?, metadata_json=?, source_ref=?, source_refs_json=?, access_count=?,
		last_accessed_at=?, valid_from=?, valid_until=?, source_record_id=?, created_at=?, updated_at=?, deleted_at=?
		WHERE id=?`,
		memory.Type, memory.Content, string(memory.Scope.Type), memory.Scope.ID, memory.Importance,
		memory.Confidence, string(memory.Status), string(tags), string(entities), string(metadata),
		memory.SourceRef, string(sourceRefs), memory.AccessCount, nullTime(memory.LastAccessedAt),
		nullTime(memory.ValidFrom), nullTime(memory.ValidUntil), nullString(memory.SourceRecordID),
		formatTime(created), formatTime(updated), nullTime(deleted), string(memory.ID))
	if err != nil { return fmt.Errorf("update memory: %w", err) }
	affected, err := res.RowsAffected()
	if err != nil { return fmt.Errorf("read memory update result: %w", err) }
	if affected == 0 { return notFound("memory") }
	return nil
}


func (r *memoryRepository) ListMemoriesForVectorIndex(ctx context.Context, afterID domain.MemoryID, limit int) ([]domain.Memory, error) {
	if limit <= 0 { limit = 100 }
	if limit > 1000 { limit = 1000 }
	rows, err := r.q.QueryContext(ctx, `SELECT id, memory_type, content, scope_type, scope_id,
		importance, confidence, status, tags_json, entities_json, metadata_json, source_ref, source_refs_json,
		access_count, last_accessed_at, valid_from, valid_until, source_record_id, created_at, updated_at, deleted_at
		FROM memories
		WHERE id > ? AND status IN (?,?)
		ORDER BY id
		LIMIT ?`,
		string(afterID), string(domain.MemoryActive), string(domain.MemoryArchived), limit)
	if err != nil { return nil, fmt.Errorf("list memories for vector indexing: %w", err) }
	defer rows.Close()
	out := make([]domain.Memory, 0)
	for rows.Next() {
		memory, err := scanMemory(rows)
		if err != nil { return nil, err }
		out = append(out, memory)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate memories for vector indexing: %w", err) }
	return out, nil
}

type rowScanner interface { Scan(...any) error }

func scanMemory(row rowScanner) (domain.Memory, error) {
	var m domain.Memory
	var id, scopeType, status string
	var tagsJSON, entitiesJSON, metadataJSON, sourceRefsJSON []byte
	var lastAccessed, deletedAt sql.NullString
	var validFrom, validUntil sql.NullString
	var sourceRecordID sql.NullString
	var createdAt, updatedAt string
	err := row.Scan(&id, &m.Type, &m.Content, &scopeType, &m.Scope.ID, &m.Importance,
		&m.Confidence, &status, &tagsJSON, &entitiesJSON, &metadataJSON, &m.SourceRef,
		&sourceRefsJSON, &m.AccessCount, &lastAccessed, &validFrom, &validUntil, &sourceRecordID, &createdAt, &updatedAt, &deletedAt)
	if err != nil {
		if isNoRows(err) { return domain.Memory{}, notFound("memory") }
		return domain.Memory{}, fmt.Errorf("scan memory: %w", err)
	}
	m.ID = domain.MemoryID(id)
	m.Scope.Type = domain.ScopeType(scopeType)
	m.Status = domain.MemoryStatus(status)
	if m.Tags, err = decodeStringSlice(tagsJSON); err != nil { return domain.Memory{}, err }
	if m.Entities, err = decodeStringSlice(entitiesJSON); err != nil { return domain.Memory{}, err }
	if m.Metadata, err = decodeStringMap(metadataJSON); err != nil { return domain.Memory{}, err }
	if m.SourceRefs, err = decodeStringSlice(sourceRefsJSON); err != nil { return domain.Memory{}, err }
	m.SourceRefs = m.CanonicalSourceRefs()
	if m.LastAccessedAt, err = scanTime(lastAccessed); err != nil { return domain.Memory{}, err }
	if m.ValidFrom, err = scanTime(validFrom); err != nil { return domain.Memory{}, err }
	if m.ValidUntil, err = scanTime(validUntil); err != nil { return domain.Memory{}, err }
	if sourceRecordID.Valid { m.SourceRecordID = sourceRecordID.String }
	if m.DeletedAt, err = scanTime(deletedAt); err != nil { return domain.Memory{}, err }
	m.CreatedAt, err = time.Parse(timestampLayout, createdAt)
	if err != nil { return domain.Memory{}, fmt.Errorf("parse memory created_at: %w", err) }
	m.UpdatedAt, err = time.Parse(timestampLayout, updatedAt)
	if err != nil { return domain.Memory{}, fmt.Errorf("parse memory updated_at: %w", err) }
	return m, nil
}

var _ ports.MemoryRepository = (*memoryRepository)(nil)
