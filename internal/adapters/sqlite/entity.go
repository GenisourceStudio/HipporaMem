package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

type entityRepo struct{ db *sql.DB }

func (r *entityRepo) Create(ctx context.Context, e *domain.Entity) error {
	aliases, err := json.Marshal(e.Aliases)
	if err != nil {
		return fmt.Errorf("marshal entity aliases: %w", err)
	}
	meta, err := marshalMetadata(e.Metadata)
	if err != nil {
		return fmt.Errorf("marshal entity metadata: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO entities (
			id, owner_id, tenant_id, entity_type, canonical_name, normalized_name,
			aliases_json, description, metadata_json, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID.String(), e.OwnerID, e.TenantID, e.EntityType, e.CanonicalName, e.NormalizedName,
		aliases, e.Description, meta, nowISO(), nowISO(),
	)
	if err != nil {
		return fmt.Errorf("insert entity: %w", err)
	}
	return nil
}

func (r *entityRepo) Get(ctx context.Context, id domain.ID) (*domain.Entity, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, owner_id, tenant_id, entity_type, canonical_name, normalized_name,
			aliases_json, description, metadata_json, created_at, updated_at
		FROM entities WHERE id = ?`, id.String())
	return scanEntity(row)
}

func (r *entityRepo) GetByNormalizedName(ctx context.Context, ownerID, normalizedName string) (*domain.Entity, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, owner_id, tenant_id, entity_type, canonical_name, normalized_name,
			aliases_json, description, metadata_json, created_at, updated_at
		FROM entities WHERE owner_id = ? AND normalized_name = ?`,
		ownerID, normalizedName)
	return scanEntity(row)
}

func scanEntity(row *sql.Row) (*domain.Entity, error) {
	var e domain.Entity
	var id, ownerID, tenantID, entityType, normalizedName string
	var aliasesJSON []byte
	var metaJSON []byte
	var createdAt, updatedAt string

	err := row.Scan(
		&id, &ownerID, &tenantID, &entityType, &e.CanonicalName, &normalizedName,
		&aliasesJSON, &e.Description, &metaJSON, &createdAt, &updatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, &storage.ErrNotFound{Resource: "entity"}
		}
		return nil, fmt.Errorf("scan entity: %w", err)
	}
	e.ID = domain.ID(id)
	e.OwnerID = ownerID
	e.TenantID = tenantID
	e.EntityType = entityType
	e.NormalizedName = normalizedName
	if len(aliasesJSON) > 0 {
		_ = json.Unmarshal(aliasesJSON, &e.Aliases)
	}
	e.Metadata, _ = unmarshalMetadata(metaJSON)
	if t := parseTime(createdAt); t != nil {
		e.CreatedAt = *t
	}
	if t := parseTime(updatedAt); t != nil {
		e.UpdatedAt = *t
	}
	return &e, nil
}
