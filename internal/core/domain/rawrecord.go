package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// RawRecordIDFor derives a deterministic RawRecord id from the source key so
// both the storage sink and the event processor can refer to the same record.
func RawRecordIDFor(agentID, sessionID, recordID string) string {
	sum := sha256.Sum256([]byte(agentID + "\x00" + sessionID + "\x00" + recordID))
	return "raw-" + hex.EncodeToString(sum[:16])
}

// RawRecordID identifies one stored raw source record.
type RawRecordID string

// RawRecord is the lossless original source record (raw turn text) kept in
// Core (dual-layer storage). It is the source of truth: Memories extracted
// from it link back via source_record_id.
type RawRecord struct {
	ID                string
	AgentID           string
	SessionID         string
	SourceURI         string
	RecordID          string
	Ordinal           int
	OccurredAt        *time.Time
	Payload           string
	PayloadFormat     string
	ContentHash       string
	SourceFingerprint string
	IngestedAt        time.Time
}

func (r RawRecord) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("raw record id is required")
	}
	if strings.TrimSpace(r.AgentID) == "" {
		return errors.New("raw record agent id is required")
	}
	if strings.TrimSpace(r.SessionID) == "" {
		return errors.New("raw record session id is required")
	}
	if strings.TrimSpace(r.SourceURI) == "" {
		return errors.New("raw record source uri is required")
	}
	if strings.TrimSpace(r.RecordID) == "" {
		return errors.New("raw record record id is required")
	}
	if r.Payload == "" {
		return errors.New("raw record payload is required")
	}
	if strings.TrimSpace(r.PayloadFormat) == "" {
		return errors.New("raw record payload format is required")
	}
	if strings.TrimSpace(r.ContentHash) == "" {
		return errors.New("raw record content hash is required")
	}
	if r.IngestedAt.IsZero() {
		return errors.New("raw record ingested_at is required")
	}
	return nil
}
