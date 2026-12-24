// Package runtime coordinates incremental Agent reads and checkpoint commits.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hippora/internal/agent/contract"
)

type Runtime struct {
	adapter contract.AgentAdapter
	checkpoints contract.CheckpointStore
	processor contract.EventProcessor
	rawSink contract.RawRecordSink
	now func() time.Time
}

// WithRawRecordSink sets an optional sink that persists each raw source record
// before it is normalized (dual-layer storage: Core keeps the lossless
// original). Returns the runtime for chaining.
func (r *Runtime) WithRawRecordSink(sink contract.RawRecordSink) *Runtime {
	if r != nil { r.rawSink = sink }
	return r
}

type SyncResult struct {
	RecordsRead int
	EventsProcessed int
	Checkpoint contract.Cursor
}

func New(adapter contract.AgentAdapter, checkpoints contract.CheckpointStore, processor contract.EventProcessor) (*Runtime, error) {
	if adapter == nil { return nil, errors.New("Agent Adapter is required") }
	if checkpoints == nil { return nil, errors.New("Checkpoint Store is required") }
	if processor == nil { return nil, errors.New("Unified Event Processor is required") }
	return &Runtime{adapter:adapter, checkpoints:checkpoints, processor:processor, now:time.Now}, nil
}

// SyncSession reads one incremental batch. For each raw record it normalizes
// and processes every emitted event before advancing the checkpoint past that
// record. If processing or checkpoint persistence fails, replay is safe only
// when EventProcessor deduplicates by stable EventID.
func (r *Runtime) SyncSession(ctx context.Context, ref contract.SessionRef) (SyncResult, error) {
	if ref.AgentID == "" || ref.SessionID == "" || ref.SourceID == "" {
		return SyncResult{}, errors.New("AgentID, SessionID, and SourceID are required")
	}
	checkpoint, err := r.checkpoints.Load(ctx, ref, r.adapter.Name())
	if err != nil {
		if !errors.Is(err, contract.ErrCheckpointNotFound) {
			return SyncResult{}, fmt.Errorf("load Agent checkpoint: %w", err)
		}
		checkpoint = contract.Checkpoint{
			AdapterName:r.adapter.Name(), AgentID:ref.AgentID, SessionID:ref.SessionID,
		}
	}
	if checkpoint.AdapterName != r.adapter.Name() ||
		checkpoint.AgentID != ref.AgentID || checkpoint.SessionID != ref.SessionID {
		return SyncResult{}, errors.New("checkpoint identity does not match Agent session")
	}

	batch, err := r.adapter.Read(ctx, ref, checkpoint.Cursor)
	if err != nil { return SyncResult{}, fmt.Errorf("read Agent session: %w", err) }
	if batch.SourceFingerprint == "" {
		return SyncResult{}, errors.New("Agent Adapter must provide a stable source fingerprint")
	}
	if checkpoint.SourceFingerprint != "" && checkpoint.SourceFingerprint != batch.SourceFingerprint {
		return SyncResult{}, fmt.Errorf("%w: adapter=%s session=%s", contract.ErrSourceChanged, ref.AgentID, ref.SessionID)
	}

	result := SyncResult{RecordsRead:len(batch.Records), Checkpoint:checkpoint.Cursor}
	for _, record := range batch.Records {
		if record.RecordID == "" { return result, errors.New("Agent Adapter returned a raw record without RecordID") }
		if record.CursorAfter.Value == "" || record.CursorAfter.Value == checkpoint.Cursor.Value {
			return result, fmt.Errorf("Agent record %q has no advancing post-record cursor", record.RecordID)
		}
		if r.rawSink != nil {
			if err := r.rawSink.StoreRawRecord(ctx, ref, record, ""); err != nil {
				return result, fmt.Errorf("store raw record %q: %w", record.RecordID, err)
			}
		}
		events, err := r.adapter.Normalize(ctx, ref, record)
		if err != nil { return result, fmt.Errorf("normalize Agent record %q: %w", record.RecordID, err) }

		lastEventKey := checkpoint.LastEventKey
		for _, event := range events {
			if err := validateEvent(ref, record.RecordID, event); err != nil {
				return result, fmt.Errorf("validate normalized Agent event from record %q: %w", record.RecordID, err)
			}
			if err := r.processor.Process(ctx, event); err != nil {
				return result, fmt.Errorf("process Unified Session Event %q: %w", event.EventID, err)
			}
			result.EventsProcessed++
			lastEventKey = event.EventID
		}

		next := checkpoint
		next.Cursor = record.CursorAfter
		next.SourceFingerprint = batch.SourceFingerprint
		next.LastEventKey = lastEventKey
		next.UpdatedAt = r.now().UTC()
		if err := r.checkpoints.Save(ctx, next); err != nil {
			return result, fmt.Errorf("save checkpoint after Agent record %q: %w", record.RecordID, err)
		}
		checkpoint = next
		result.Checkpoint = next.Cursor
	}
	if len(batch.Records) == 0 && checkpoint.SourceFingerprint == "" {
		next := checkpoint
		next.SourceFingerprint = batch.SourceFingerprint
		next.UpdatedAt = r.now().UTC()
		if err := r.checkpoints.Save(ctx, next); err != nil {
			return result, fmt.Errorf("save checkpoint for empty Agent batch: %w", err)
		}
		result.Checkpoint = next.Cursor
	}
	return result, nil
}

func validateEvent(ref contract.SessionRef, recordID string, event contract.SessionEvent) error {
	if event.EventID == "" { return errors.New("normalized event ID is required for idempotent replay") }
	if event.AgentID != ref.AgentID { return errors.New("normalized event AgentID does not match session") }
	if event.SessionID != ref.SessionID { return errors.New("normalized event SessionID does not match session") }
	if event.EventType == "" { return errors.New("normalized event type is required") }
	if event.Source.RecordID == "" { return errors.New("normalized event source RecordID is required") }
	if event.Source.RecordID != recordID { return errors.New("normalized event source RecordID does not match raw record") }
	return nil
}

type SessionSyncResult struct {
	Session contract.SessionRef
	Result SyncResult
}

// SyncDiscoveredSessions discovers source sessions and processes one available
// batch per session. A scheduler can call it repeatedly to continue catching up
// while bounding work performed by one scheduling tick.
func (r *Runtime) SyncDiscoveredSessions(ctx context.Context) ([]SessionSyncResult, error) {
	if r == nil || r.adapter == nil { return nil, errors.New("Agent Adapter is not configured") }
	sessions, err := r.adapter.Discover(ctx)
	if err != nil { return nil, fmt.Errorf("discover Agent sessions: %w", err) }
	results := make([]SessionSyncResult, 0, len(sessions))
	for _, session := range sessions {
		result, err := r.SyncSession(ctx, session)
		if err != nil {
			return results, fmt.Errorf("sync discovered session %s/%s: %w", session.AgentID, session.SessionID, err)
		}
		results = append(results, SessionSyncResult{Session:session, Result:result})
	}
	return results, nil
}
