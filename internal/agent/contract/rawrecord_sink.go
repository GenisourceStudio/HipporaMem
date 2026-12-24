package contract

import (
	"context"
)

// RawRecordSink receives the raw source record before it is normalized. The
// implementation persists it (dual-layer storage: Core keeps the lossless
// original record). Sinks must be idempotent: a replay of the same record
// (same agent/session/record id) must not fail.
type RawRecordSink interface {
	StoreRawRecord(ctx context.Context, ref SessionRef, record RawRecord, sourceURI string) error
}
