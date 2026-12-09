package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"hippora/internal/domain"
)

type sourceRepo struct{ db sqlExecutor }

func (r *sourceRepo) Create(ctx context.Context, s *domain.Source) error {
	meta, err := marshalMetadata(s.Metadata)
	if err != nil {
		return fmt.Errorf("marshal source metadata: %w", err)
	}
	rawRetained := 0
	if s.RawContentRetained {
		rawRetained = 1
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO sources (
			id, owner_id, tenant_id, source_type, source_ref, source_event_id,
			actor, event_at, evidence_pointer, trust_level, raw_content_retained,
			metadata_json, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID.String(), s.OwnerID, s.TenantID, string(s.SourceType), s.SourceRef, s.SourceEventID.String(),
		s.Actor, fmtTime(s.EventAt), s.EvidencePointer, s.TrustLevel, rawRetained,
		meta, nowISO(),
	)
	if err != nil {
		return fmt.Errorf("insert source: %w", err)
	}
	return nil
}

func (r *sourceRepo) Get(ctx context.Context, id domain.ID) (*domain.Source, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, owner_id, tenant_id, source_type, source_ref, source_event_id,
			actor, event_at, evidence_pointer, trust_level, raw_content_retained,
			metadata_json, created_at
		FROM sources WHERE id = ?`, id.String())
	return scanSource(row)
}

func scanSource(row *sql.Row) (*domain.Source, error) {
	var s domain.Source
	var id, ownerID, tenantID, sourceType, sourceEventID string
	var eventAt sql.NullString
	var rawRetained int
	var metaJSON []byte
	var createdAt string

	err := row.Scan(
		&id, &ownerID, &tenantID, &sourceType, &s.SourceRef, &sourceEventID,
		&s.Actor, &eventAt, &s.EvidencePointer, &s.TrustLevel, &rawRetained,
		&metaJSON, &createdAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("source")
		}
		return nil, fmt.Errorf("scan source: %w", err)
	}
	s.ID = domain.ID(id)
	s.OwnerID = ownerID
	s.TenantID = tenantID
	s.SourceType = domain.SourceType(sourceType)
	s.SourceEventID = domain.ID(sourceEventID)
	s.EventAt = parseTime(eventAt.String)
	s.RawContentRetained = rawRetained != 0
	s.Metadata, err = unmarshalMetadata(metaJSON)
	if err != nil {
		return nil, fmt.Errorf("unmarshal source metadata: %w", err)
	}
	if t := parseTime(createdAt); t != nil {
		s.CreatedAt = *t
	}
	return &s, nil
}
