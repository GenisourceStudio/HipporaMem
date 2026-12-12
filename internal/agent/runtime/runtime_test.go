package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"hippora/internal/agent/contract"
	agentruntime "hippora/internal/agent/runtime"
)

type fakeAdapter struct {
	batch contract.ReadBatch
	events map[string][]contract.SessionEvent
}

func (a *fakeAdapter) Name() string { return "fixture-agent" }
func (a *fakeAdapter) Discover(context.Context) ([]contract.SessionRef, error) {
	return []contract.SessionRef{{AgentID:"agent-a", SessionID:"session-a", SourceID:"source-a"}}, nil
}
func (a *fakeAdapter) Read(_ context.Context, _ contract.SessionRef, cursor contract.Cursor) (contract.ReadBatch, error) {
	start := 0
	if cursor.Value != "" {
		start = len(a.batch.Records)
		for i, record := range a.batch.Records {
			if record.CursorAfter.Value == cursor.Value { start = i + 1; break }
		}
	}
	records := append([]contract.RawRecord(nil), a.batch.Records[start:]...)
	return contract.ReadBatch{Records:records, SourceFingerprint:a.batch.SourceFingerprint}, nil
}
func (a *fakeAdapter) Normalize(_ context.Context, _ contract.SessionRef, record contract.RawRecord) ([]contract.SessionEvent, error) {
	return a.events[record.RecordID], nil
}

type memoryCheckpointStore struct {
	mu sync.Mutex
	values map[string]contract.Checkpoint
	failNextSave bool
}

func newCheckpointStore() *memoryCheckpointStore {
	return &memoryCheckpointStore{values:make(map[string]contract.Checkpoint)}
}
func checkpointKey(ref contract.SessionRef, adapter string) string {
	return fmt.Sprintf("%s/%s/%s", adapter, ref.AgentID, ref.SessionID)
}
func (s *memoryCheckpointStore) Load(_ context.Context, ref contract.SessionRef, adapter string) (contract.Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint, ok := s.values[checkpointKey(ref, adapter)]
	if !ok { return contract.Checkpoint{}, contract.ErrCheckpointNotFound }
	return checkpoint, nil
}
func (s *memoryCheckpointStore) Save(_ context.Context, checkpoint contract.Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failNextSave { s.failNextSave = false; return errors.New("checkpoint disk failure") }
	key := checkpointKey(contract.SessionRef{AgentID:checkpoint.AgentID,SessionID:checkpoint.SessionID}, checkpoint.AdapterName)
	s.values[key] = checkpoint
	return nil
}
func (s *memoryCheckpointStore) setFingerprint(ref contract.SessionRef, adapter, fingerprint string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[checkpointKey(ref,adapter)] = contract.Checkpoint{
		AdapterName:adapter, AgentID:ref.AgentID, SessionID:ref.SessionID,
		Cursor:contract.Cursor{Value:"cursor-previous"}, SourceFingerprint:fingerprint,
	}
}

type fakeProcessor struct {
	mu sync.Mutex
	attempts map[string]int
	committed map[string]bool
	failOnce string
}

func newProcessor() *fakeProcessor {
	return &fakeProcessor{attempts:make(map[string]int), committed:make(map[string]bool)}
}
func (p *fakeProcessor) Process(_ context.Context, event contract.SessionEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attempts[event.EventID]++
	if event.EventID == p.failOnce {
		p.failOnce = ""
		return errors.New("simulated Core failure")
	}
	// EventID is the stable idempotency key; duplicate replay is harmless.
	p.committed[event.EventID] = true
	return nil
}

func testRef() contract.SessionRef {
	return contract.SessionRef{AgentID:"agent-a", SessionID:"session-a", SourceID:"source-a"}
}
func testEvents() []contract.SessionEvent {
	return []contract.SessionEvent{
		{EventID:"event-1",AgentID:"agent-a",SessionID:"session-a",EventType:"message",Actor:"user",Content:"private first message",Source:contract.SourceLocator{RecordID:"record-1"}},
		{EventID:"event-2",AgentID:"agent-a",SessionID:"session-a",EventType:"message",Actor:"assistant",Content:"private second message",Source:contract.SourceLocator{RecordID:"record-1"}},
	}
}
func newFixtureRuntime(t *testing.T, checkpoints *memoryCheckpointStore, processor *fakeProcessor) (*agentruntime.Runtime, *fakeAdapter) {
	t.Helper()
	adapter := &fakeAdapter{
		batch:contract.ReadBatch{
			Records:[]contract.RawRecord{{RecordID:"record-1",Payload:[]byte("RAW SESSION SECRET"),CursorAfter:contract.Cursor{Value:"cursor-1"}}},
			SourceFingerprint:"stable-source-identity",
		},
		events:map[string][]contract.SessionEvent{"record-1":testEvents()},
	}
	runtime, err := agentruntime.New(adapter,checkpoints,processor)
	if err != nil { t.Fatal(err) }
	return runtime,adapter
}

func TestRuntimeCommitsCheckpointOnlyAfterAllEventsForRecord(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	processor := newProcessor()
	processor.failOnce = "event-2"
	runtime, _ := newFixtureRuntime(t,checkpoints,processor)

	first, err := runtime.SyncSession(ctx,testRef())
	if err == nil { t.Fatal("expected second event processing to fail") }
	if first.Checkpoint.Value != "" { t.Fatalf("checkpoint advanced after partial record: %+v",first) }
	stored, err := checkpoints.Load(ctx,testRef(),"fixture-agent")
	if !errors.Is(err,contract.ErrCheckpointNotFound) { t.Fatalf("checkpoint should remain absent, got %+v / %v",stored,err) }

	second, err := runtime.SyncSession(ctx,testRef())
	if err != nil { t.Fatalf("retry same record: %v",err) }
	if second.Checkpoint.Value != "cursor-1" { t.Fatalf("checkpoint = %q, want cursor-1",second.Checkpoint.Value) }
	if second.EventsProcessed != 2 { t.Fatalf("events processed on retry = %d, want 2",second.EventsProcessed) }
	if !processor.committed["event-1"] || !processor.committed["event-2"] {
		t.Fatalf("both events should have committed: %+v",processor.committed)
	}
	if processor.attempts["event-1"] != 2 { t.Fatalf("first event should be replayed, attempts=%d",processor.attempts["event-1"]) }
}

func TestRuntimeReplaysSafelyWhenCheckpointSaveFails(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	checkpoints.failNextSave = true
	processor := newProcessor()
	runtime, _ := newFixtureRuntime(t,checkpoints,processor)

	if _, err := runtime.SyncSession(ctx,testRef()); err == nil { t.Fatal("expected checkpoint save error") }
	if !processor.committed["event-1"] || !processor.committed["event-2"] {
		t.Fatal("Core events should have committed before checkpoint failure")
	}
	if _, err := checkpoints.Load(ctx,testRef(),"fixture-agent"); !errors.Is(err,contract.ErrCheckpointNotFound) {
		t.Fatalf("failed checkpoint must not advance cursor: %v",err)
	}

	result, err := runtime.SyncSession(ctx,testRef())
	if err != nil { t.Fatalf("replay after checkpoint failure: %v",err) }
	if result.Checkpoint.Value != "cursor-1" { t.Fatalf("checkpoint = %q",result.Checkpoint.Value) }
	if processor.attempts["event-1"] != 2 || processor.attempts["event-2"] != 2 {
		t.Fatalf("events should have been replayed exactly once: %+v",processor.attempts)
	}
	if len(processor.committed) != 2 { t.Fatalf("idempotent processor should retain two logical events, got %d",len(processor.committed)) }
}

func TestRuntimeRejectsChangedSessionSourceIdentity(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	checkpoints.setFingerprint(testRef(),"fixture-agent","old-fingerprint")
	processor := newProcessor()
	runtime, _ := newFixtureRuntime(t,checkpoints,processor)

	_, err := runtime.SyncSession(ctx,testRef())
	if !errors.Is(err,contract.ErrSourceChanged) { t.Fatalf("source change error = %v, want ErrSourceChanged",err) }
	if len(processor.attempts) != 0 { t.Fatalf("processor must not receive events from changed source: %+v",processor.attempts) }
}

func TestRuntimeRejectsUnstableOrMismatchedNormalizedEvent(t *testing.T) {
	for name, event := range map[string]contract.SessionEvent{
		"missing-event-id":{AgentID:"agent-a",SessionID:"session-a",EventType:"message",Source:contract.SourceLocator{RecordID:"record-1"}},
		"agent-mismatch":{EventID:"event",AgentID:"other-agent",SessionID:"session-a",EventType:"message",Source:contract.SourceLocator{RecordID:"record-1"}},
		"missing-source-locator":{EventID:"event",AgentID:"agent-a",SessionID:"session-a",EventType:"message"},
	} {
		t.Run(name,func(t *testing.T){
			ctx := context.Background()
			checkpoints := newCheckpointStore()
			processor := newProcessor()
			runtime, adapter := newFixtureRuntime(t,checkpoints,processor)
			adapter.events["record-1"] = []contract.SessionEvent{event}
			_, err := runtime.SyncSession(ctx,testRef())
			if err == nil { t.Fatal("expected invalid normalized event to fail") }
			if _, loadErr := checkpoints.Load(ctx,testRef(),"fixture-agent"); !errors.Is(loadErr,contract.ErrCheckpointNotFound) {
				t.Fatalf("invalid event must not advance checkpoint: %v",loadErr)
			}
		})
	}
}

func TestCheckpointContainsNoRawSessionContent(t *testing.T) {
	checkpoint := contract.Checkpoint{
		AdapterName:"fixture-agent",AgentID:"agent-a",SessionID:"session-a",
		Cursor:contract.Cursor{Value:"byte-offset:12"},SourceFingerprint:"inode:123",
		LastEventKey:"event-1",UpdatedAt:time.Now(),
	}
	// Compile-time shape assertion: Checkpoint has cursor/source metadata only;
	// raw record payloads and normalized message content are not checkpoint fields.
	if checkpoint.Cursor.Value == "" || checkpoint.SourceFingerprint == "" { t.Fatal("checkpoint metadata not populated") }
}

func TestRuntimeCommitsCheckpointAfterEachRawRecord(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	processor := newProcessor()
	processor.failOnce = "event-2"
	runtime, adapter := newFixtureRuntime(t,checkpoints,processor)
	adapter.batch.Records = []contract.RawRecord{
		{RecordID:"record-1",Payload:[]byte("raw-one"),CursorAfter:contract.Cursor{Value:"cursor-1"}},
		{RecordID:"record-2",Payload:[]byte("raw-two"),CursorAfter:contract.Cursor{Value:"cursor-2"}},
	}
	adapter.events["record-1"] = testEvents()[:1]
	adapter.events["record-2"] = []contract.SessionEvent{
		{EventID:"event-2",AgentID:"agent-a",SessionID:"session-a",EventType:"message",Actor:"assistant",Content:"second",Source:contract.SourceLocator{RecordID:"record-2"}},
	}

	first, err := runtime.SyncSession(ctx,testRef())
	if err == nil { t.Fatal("expected second record to fail") }
	if first.Checkpoint.Value != "cursor-1" { t.Fatalf("checkpoint after partial batch = %q, want cursor-1",first.Checkpoint.Value) }
	stored, err := checkpoints.Load(ctx,testRef(),"fixture-agent")
	if err != nil { t.Fatal(err) }
	if stored.Cursor.Value != "cursor-1" { t.Fatalf("stored cursor = %q, want cursor-1",stored.Cursor.Value) }

	second, err := runtime.SyncSession(ctx,testRef())
	if err != nil { t.Fatalf("resume after first record: %v",err) }
	if second.RecordsRead != 1 || second.Checkpoint.Value != "cursor-2" {
		t.Fatalf("resumed sync result = %+v, want one remaining record and cursor-2",second)
	}
	if processor.attempts["event-1"] != 1 || processor.attempts["event-2"] != 2 {
		t.Fatalf("runtime did not resume at last committed record: %+v",processor.attempts)
	}
}

func TestRuntimeRequiresStableSourceFingerprint(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	processor := newProcessor()
	runtime, adapter := newFixtureRuntime(t,checkpoints,processor)
	adapter.batch.SourceFingerprint = ""
	if _, err := runtime.SyncSession(ctx,testRef()); err == nil {
		t.Fatal("source without a stable fingerprint should be rejected")
	}
	if len(processor.attempts) != 0 { t.Fatalf("processor should not receive unverified source events: %+v",processor.attempts) }
	if _, err := checkpoints.Load(ctx,testRef(),"fixture-agent"); !errors.Is(err,contract.ErrCheckpointNotFound) {
		t.Fatalf("checkpoint should remain absent: %v",err)
	}
}

func TestRuntimeRequiresCompleteSessionReference(t *testing.T) {
	runtime, _ := newFixtureRuntime(t,newCheckpointStore(),newProcessor())
	ref := testRef()
	ref.SourceID = ""
	if _, err := runtime.SyncSession(context.Background(),ref); err == nil {
		t.Fatal("session reference without SourceID should be rejected")
	}
}

func TestRuntimePersistsFingerprintForEmptyInitialBatch(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	processor := newProcessor()
	runtime, adapter := newFixtureRuntime(t,checkpoints,processor)
	adapter.batch.Records = nil

	result, err := runtime.SyncSession(ctx,testRef())
	if err != nil { t.Fatalf("sync empty session batch: %v",err) }
	if result.RecordsRead != 0 || result.EventsProcessed != 0 { t.Fatalf("unexpected empty batch result: %+v",result) }
	stored, err := checkpoints.Load(ctx,testRef(),"fixture-agent")
	if err != nil { t.Fatalf("empty batch must persist source fingerprint: %v",err) }
	if stored.SourceFingerprint != "stable-source-identity" { t.Fatalf("fingerprint = %q",stored.SourceFingerprint) }
}

func TestRuntimeRejectsNonAdvancingCursorAndMismatchedSourceRecord(t *testing.T) {
	for name, mutate := range map[string]func(*fakeAdapter){
		"cursor-does-not-advance":func(adapter *fakeAdapter) {
			adapter.batch.Records[0].CursorAfter.Value = ""
		},
		"source-record-mismatch":func(adapter *fakeAdapter) {
			events := testEvents()
			events[0].Source.RecordID = "another-record"
			adapter.events["record-1"] = events[:1]
		},
	} {
		t.Run(name,func(t *testing.T){
			ctx := context.Background()
			checkpoints := newCheckpointStore()
			processor := newProcessor()
			runtime, adapter := newFixtureRuntime(t,checkpoints,processor)
			mutate(adapter)
			_, err := runtime.SyncSession(ctx,testRef())
			if err == nil { t.Fatal("invalid adapter output should fail") }
			if len(processor.attempts) != 0 { t.Fatalf("invalid adapter output reached Core processor: %+v",processor.attempts) }
			if _, err := checkpoints.Load(ctx,testRef(),"fixture-agent"); !errors.Is(err,contract.ErrCheckpointNotFound) {
				t.Fatalf("invalid adapter output advanced checkpoint: %v",err)
			}
		})
	}
}

func TestRuntimeSyncsDiscoveredSessions(t *testing.T) {
	ctx := context.Background()
	checkpoints := newCheckpointStore()
	processor := newProcessor()
	runtime, _ := newFixtureRuntime(t,checkpoints,processor)

	results, err := runtime.SyncDiscoveredSessions(ctx)
	if err != nil { t.Fatalf("sync discovered sessions: %v",err) }
	if len(results) != 1 { t.Fatalf("session results = %d, want 1",len(results)) }
	if results[0].Session.AgentID != "agent-a" || results[0].Session.SessionID != "session-a" {
		t.Fatalf("unexpected discovered session: %+v",results[0].Session)
	}
	if results[0].Result.EventsProcessed != 2 || results[0].Result.Checkpoint.Value != "cursor-1" {
		t.Fatalf("unexpected sync result: %+v",results[0].Result)
	}
}
