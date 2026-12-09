package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"hippora/internal/domain"
)

type versionRepo struct{ db sqlExecutor }

func (r *versionRepo) Create(ctx context.Context, v *domain.MemoryVersion) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO memory_versions (
			id, memory_id, version_no, content, cognitive_type, content_category,
			confidence, importance, status, change_type, change_reason,
			source_id, created_at, created_by
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.ID.String(), v.MemoryID.String(), v.VersionNo, v.Content,
		string(v.CognitiveType), string(v.ContentCategory),
		v.Confidence, v.Importance, string(v.Status), string(v.ChangeType), v.ChangeReason,
		v.SourceID.String(), nowISO(), v.CreatedBy,
	)
	if err != nil {
		return fmt.Errorf("insert memory version: %w", err)
	}
	return nil
}

func (r *versionRepo) Get(ctx context.Context, memoryID domain.ID, versionNo int) (*domain.MemoryVersion, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, memory_id, version_no, content, cognitive_type, content_category,
			confidence, importance, status, change_type, change_reason,
			source_id, created_at, created_by
		FROM memory_versions WHERE memory_id = ? AND version_no = ?`,
		memoryID.String(), versionNo)
	return scanVersion(row)
}

func (r *versionRepo) List(ctx context.Context, memoryID domain.ID) ([]*domain.MemoryVersion, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, memory_id, version_no, content, cognitive_type, content_category,
			confidence, importance, status, change_type, change_reason,
			source_id, created_at, created_by
		FROM memory_versions WHERE memory_id = ? ORDER BY version_no ASC`,
		memoryID.String())
	if err != nil {
		return nil, fmt.Errorf("list memory versions: %w", err)
	}
	defer rows.Close()

	var out []*domain.MemoryVersion
	for rows.Next() {
		v, err := scanVersionRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanVersion(row *sql.Row) (*domain.MemoryVersion, error) {
	var v domain.MemoryVersion
	var id, memoryID, ct, cc, status, changeType string
	var sourceID string
	var createdAt string
	err := row.Scan(
		&id, &memoryID, &v.VersionNo, &v.Content, &ct, &cc,
		&v.Confidence, &v.Importance, &status, &changeType, &v.ChangeReason,
		&sourceID, &createdAt, &v.CreatedBy,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("memory version")
		}
		return nil, fmt.Errorf("scan memory version: %w", err)
	}
	v.ID = domain.ID(id)
	v.MemoryID = domain.ID(memoryID)
	v.CognitiveType = domain.CognitiveType(ct)
	v.ContentCategory = domain.ContentCategory(cc)
	v.Status = domain.LifecycleStatus(status)
	v.ChangeType = domain.ChangeType(changeType)
	v.SourceID = domain.ID(sourceID)
	if t := parseTime(createdAt); t != nil {
		v.CreatedAt = *t
	}
	return &v, nil
}

func scanVersionRows(rows *sql.Rows) (*domain.MemoryVersion, error) {
	var v domain.MemoryVersion
	var id, memoryID, ct, cc, status, changeType string
	var sourceID string
	var createdAt string
	err := rows.Scan(
		&id, &memoryID, &v.VersionNo, &v.Content, &ct, &cc,
		&v.Confidence, &v.Importance, &status, &changeType, &v.ChangeReason,
		&sourceID, &createdAt, &v.CreatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("scan memory version: %w", err)
	}
	v.ID = domain.ID(id)
	v.MemoryID = domain.ID(memoryID)
	v.CognitiveType = domain.CognitiveType(ct)
	v.ContentCategory = domain.ContentCategory(cc)
	v.Status = domain.LifecycleStatus(status)
	v.ChangeType = domain.ChangeType(changeType)
	v.SourceID = domain.ID(sourceID)
	if t := parseTime(createdAt); t != nil {
		v.CreatedAt = *t
	}
	return &v, nil
}
