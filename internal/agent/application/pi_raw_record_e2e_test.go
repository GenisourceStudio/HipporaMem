package application_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqliteagent"
	"hippora/internal/adapters/sqlitecore"
	piadapter "hippora/internal/agent/adapters/pi"
	agentapplication "hippora/internal/agent/application"
	agentruntime "hippora/internal/agent/runtime"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	policyregistry "hippora/internal/domainpolicy/registry"
)

// TestPiSessionStoresRawRecordAndLinksMemory is the dual-layer storage
// end-to-end test: a Pi session record is persisted losslessly (raw_records)
// and the extracted Memory links back via source_record_id.
func TestPiSessionStoresRawRecordAndLinksMemory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	sessionDir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sessionID := "pi-raw-session"
	sessionPath := filepath.Join(sessionDir, sessionID+".jsonl")
	header, _ := json.Marshal(map[string]any{"type": "session", "version": 3, "id": sessionID, "timestamp": "2026-12-10T08:00:00.000Z", "cwd": "/tmp/hippora-project"})
	entry, _ := json.Marshal(map[string]any{"type": "message", "id": "entry-raw-1", "parentId": nil, "timestamp": "2026-12-10T08:01:00.000Z", "message": map[string]any{"role": "user", "content": "The raw original wording about the SQLite adapter choice."}})
	fixture := append(append(append([]byte{}, header...), '\n'), entry...)
	fixture = append(fixture, '\n')
	if err := os.WriteFile(sessionPath, fixture, 0o600); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(root, "hippora.db")
	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	checkpoints, err := sqliteagent.OpenCheckpointStore(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkpoints.Close()
	piAdapter, err := piadapter.New(piadapter.Options{SessionDir: sessionDir})
	if err != nil {
		t.Fatal(err)
	}
	extractor := &fakeMemoryExtractor{candidates: []domain.MemoryCandidate{{Type: "project_fact", Content: "The project uses a dedicated Core SQLite adapter.", Confidence: .9, Importance: .8}}}
	policy := mustMappedProjectPolicy(t, map[string]string{"/tmp/hippora-project": "project-raw-e2e"})
	registry, err := policyregistry.New(policy)
	if err != nil {
		t.Fatal(err)
	}
	memoryService := coreapp.NewMemoryService(store, nil)
	eventProcessor, err := agentapplication.NewRegisteredMemoryEventProcessor(memoryService, extractor, registry, policy.Name())
	if err != nil {
		t.Fatal(err)
	}
	rt, err := agentruntime.New(piAdapter, checkpoints, eventProcessor)
	if err != nil {
		t.Fatal(err)
	}
	rt.WithRawRecordSink(sqlitecore.NewRawRecordSink(store))

	if _, err := rt.SyncDiscoveredSessions(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}

	// raw record must be stored (lossless) and the memory must link to it.
	n, err := store.CountRawRecords(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("raw records = %d, want 1", n)
	}
	raws, err := store.ListRawRecordsBySession(ctx, "pi", sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(raws) != 1 {
		t.Fatalf("raw records for session = %d", len(raws))
	}
	if raws[0].RecordID != "entry-raw-1" {
		t.Fatalf("raw record id = %q", raws[0].RecordID)
	}
	if raws[0].Payload == "" {
		t.Fatal("raw payload empty")
	}

	memories, err := store.SearchMemories(ctx, domain.MemorySearchRequest{Query: "dedicated Core SQLite adapter", VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "project-raw-e2e"}}, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(memories) != 1 {
		t.Fatalf("memories = %d, want 1", len(memories))
	}
	want := domain.RawRecordIDFor("pi", sessionID, "entry-raw-1")
	if memories[0].SourceRecordID != want {
		t.Fatalf("memory source_record_id = %q, want %q", memories[0].SourceRecordID, want)
	}
	if memories[0].SourceRecordID != raws[0].ID {
		t.Fatalf("memory source_record_id %q != raw record id %q", memories[0].SourceRecordID, raws[0].ID)
	}
}
