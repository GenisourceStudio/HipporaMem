package ports

import (
	"context"

	"hippora/internal/core/domain"
)

// RawRecordRepository persists the lossless original source records (dual-layer
// storage). A raw record is keyed by (agent_id, session_id, record_id) so a
// replay of the same source record is idempotent.
type RawRecordRepository interface {
	// UpsertRawRecord inserts the record, or returns the existing row when the
	// same (agent_id, session_id, record_id) key already exists.
	UpsertRawRecord(ctx context.Context, record domain.RawRecord) (domain.RawRecord, bool, error)
	GetRawRecord(ctx context.Context, id string) (domain.RawRecord, error)
	GetRawRecordBySource(ctx context.Context, agentID, sessionID, recordID string) (domain.RawRecord, error)
	// ListRawRecordsBySession returns raw records ordered by ordinal.
	ListRawRecordsBySession(ctx context.Context, agentID, sessionID string) ([]domain.RawRecord, error)
	CountRawRecords(ctx context.Context) (int, error)
}
