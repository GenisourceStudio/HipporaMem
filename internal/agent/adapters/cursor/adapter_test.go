package cursor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/agent/contract"
)

const sessionID = "cursor-session-123"

func userRecord(id, text string) string {
	return `{"id":"` + id + `","role":"user","cwd":"/workspace/demo","timestamp":"2026-12-13T11:00:00Z","content":[{"type":"text","text":"` + text + `"}]}`
}

func writeTranscript(t *testing.T, root, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(root, "agent-transcripts", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newAdapter(t *testing.T, root string) *Adapter {
	t.Helper()
	adapter, err := New(Options{SessionDir: root})
	if err != nil {
		t.Fatalf("new Cursor adapter: %v", err)
	}
	return adapter
}

func TestDiscoverFindsRoleBasedTranscripts(t *testing.T) {
	root := t.TempDir()
	path := writeTranscript(t, root, sessionID+".jsonl", userRecord("c-1", "hello"))
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTranscript(t, root, "unknown.jsonl", `{"role":"system","content":"not a transcript"}`)
	sessions, err := newAdapter(t, root).Discover(context.Background())
	if err != nil {
		t.Fatalf("discover Cursor sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].SessionID != sessionID || sessions[0].SourceID != path {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}
	if sessions[0].AgentID != AgentID || sessions[0].Metadata["workspace_path"] != "/workspace/demo" {
		t.Fatalf("unexpected session ref: %+v", sessions[0])
	}
}

func TestReadIncrementalAndSourceChangeDetection(t *testing.T) {
	root := t.TempDir()
	path := writeTranscript(t, root, sessionID+".jsonl", userRecord("c-1", "question"))
	adapter := newAdapter(t, root)
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: path}

	first, err := adapter.Read(context.Background(), ref, contract.Cursor{})
	if err != nil {
		t.Fatalf("initial read: %v", err)
	}
	if len(first.Records) != 1 || first.Records[0].RecordID != "c-1" || first.SourceFingerprint == "" {
		t.Fatalf("unexpected first batch: %+v", first.Records)
	}
	appended := `{"id":"c-2","role":"assistant","cwd":"/workspace/demo","timestamp":"2026-12-13T11:01:00Z","content":{"type":"text","text":"answer"}}`
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(appended + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := adapter.Read(context.Background(), ref, first.Records[0].CursorAfter)
	if err != nil {
		t.Fatalf("incremental read: %v", err)
	}
	if len(second.Records) != 1 || second.Records[0].RecordID != "c-2" || second.SourceFingerprint != first.SourceFingerprint {
		t.Fatalf("unexpected second batch: %+v", second.Records)
	}

	writeTranscript(t, root, sessionID+".jsonl", userRecord("c-1", "tampered"), appended)
	_, err = adapter.Read(context.Background(), ref, first.Records[0].CursorAfter)
	if !errors.Is(err, contract.ErrSourceChanged) {
		t.Fatalf("rewrite error = %v, want ErrSourceChanged", err)
	}
}

func TestReadRejectsSourceOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	writeTranscript(t, filepath.Dir(outside), sessionID+".jsonl", userRecord("c-1", "hello"))
	_, err := newAdapter(t, root).Read(context.Background(), contract.SessionRef{
		AgentID: AgentID, SessionID: sessionID, SourceID: outside,
	}, contract.Cursor{})
	if err == nil {
		t.Fatal("source outside configured root should be rejected")
	}
}

func TestNormalizeRolesAndTimestampFormats(t *testing.T) {
	adapter := newAdapter(t, t.TempDir())
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: "/tmp/transcript.jsonl"}
	tests := []struct {
		name, recordID, payload, wantType, wantActor, wantContent string
		wantTime                                                  time.Time
	}{
		{
			name: "user", recordID: "c-1", payload: userRecord("c-1", "question"),
			wantType: "message.user", wantActor: "user", wantContent: "question",
			wantTime: time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC),
		},
		{
			name: "assistant", recordID: "c-2", payload: `{"id":"c-2","role":"assistant","timestamp":1765623600000,"content":"answer"}`,
			wantType: "message.assistant", wantActor: "assistant", wantContent: "answer",
			wantTime: time.UnixMilli(1765623600000).UTC(),
		},
		{
			name: "tool", recordID: "c-3", payload: `{"id":"c-3","role":"tool","timestamp":"2026-12-13T11:02:00Z","content":[{"type":"text","text":"tool output"}]}`,
			wantType: "tool.result", wantActor: "tool", wantContent: "tool output",
			wantTime: time.Date(2026, 12, 13, 11, 2, 0, 0, time.UTC),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events, err := adapter.Normalize(context.Background(), ref, contract.RawRecord{RecordID: test.recordID, Payload: []byte(test.payload)})
			if err != nil {
				t.Fatal(err)
			}
			if len(events) != 1 {
				t.Fatalf("events = %d, want 1: %+v", len(events), events)
			}
			event := events[0]
			if event.EventType != test.wantType || event.Actor != test.wantActor || event.Content != test.wantContent {
				t.Fatalf("unexpected event: %+v", event)
			}
			if !event.OccurredAt.Equal(test.wantTime) {
				t.Fatalf("occurredAt = %v, want %v", event.OccurredAt, test.wantTime)
			}
			if event.Source.RecordID == "" || event.Source.URI != "agent://cursor/session/"+sessionID {
				t.Fatalf("unexpected source locator: %+v", event.Source)
			}
		})
	}
}

func TestNormalizeSkipsUnknownRolesAndSensitiveBlocks(t *testing.T) {
	adapter := newAdapter(t, t.TempDir())
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: "/tmp/transcript.jsonl"}
	events, err := adapter.Normalize(context.Background(), ref, contract.RawRecord{
		RecordID: "system", Payload: []byte(`{"id":"system","role":"system","content":[{"type":"text","text":"ignore"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("unknown role should be skipped: %+v", events)
	}
	payload := `{"id":"c-4","role":"assistant","timestamp":"2026-12-13T11:03:00Z","content":[{"type":"text","text":"Visible"},{"type":"thinking","text":"private reasoning"},{"type":"image","data":"BASE64-SECRET"}]}`
	events, err = adapter.Normalize(context.Background(), ref, contract.RawRecord{RecordID: "c-4", Payload: []byte(payload)})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Content != "Visible" {
		t.Fatalf("unexpected event: %+v", events)
	}
	for _, secret := range []string{"private reasoning", "BASE64-SECRET"} {
		if strings.Contains(events[0].Content, secret) {
			t.Fatalf("sensitive block %q leaked", secret)
		}
	}
}

func TestAdapterDoesNotModifySource(t *testing.T) {
	root := t.TempDir()
	path := writeTranscript(t, root, sessionID+".jsonl", userRecord("c-1", "read only"))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	adapter := newAdapter(t, root)
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: path}
	batch, err := adapter.Read(context.Background(), ref, contract.Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Normalize(context.Background(), ref, batch.Records[0]); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("Cursor adapter modified the source transcript")
	}
}
