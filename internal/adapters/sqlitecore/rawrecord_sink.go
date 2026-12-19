package sqlitecore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"hippora/internal/agent/contract"
	"hippora/internal/core/domain"
)

// RawRecordSink implements contract.RawRecordSink: it persists the lossless raw
// source record (dual-layer storage) before it is normalized.
type RawRecordSink struct {
	store *Store
	now   func() time.Time
}

// NewRawRecordSink returns a sink backed by the given Core store.
func NewRawRecordSink(store *Store) *RawRecordSink {
	return &RawRecordSink{store: store, now: time.Now}
}

// StoreRawRecord upserts one raw record keyed by (agent, session, record id).
// Content hash covers the payload so a changed record is observable.
func (s *RawRecordSink) StoreRawRecord(ctx context.Context, ref contract.SessionRef, record contract.RawRecord, sourceURI string) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("raw record sink is not configured")
	}
	sum := sha256.Sum256(record.Payload)
	hash := "sha256:" + hex.EncodeToString(sum[:])
	if sourceURI == "" {
		sourceURI = "agent://" + ref.AgentID + "/session/" + ref.SessionID
	}
	raw := domain.RawRecord{
		ID:      domain.RawRecordIDFor(ref.AgentID, ref.SessionID, record.RecordID),
		AgentID: ref.AgentID, SessionID: ref.SessionID, SourceURI: sourceURI,
		RecordID: record.RecordID, Payload: string(record.Payload),
		PayloadFormat: "jsonl-entry", ContentHash: hash,
		IngestedAt: s.now().UTC(),
	}
	if _, _, err := s.store.UpsertRawRecord(ctx, raw); err != nil {
		return err
	}
	return nil
}

var _ contract.RawRecordSink = (*RawRecordSink)(nil)
