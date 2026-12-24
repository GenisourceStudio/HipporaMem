package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/agent/contract"
)

const sessionID = "11111111-2222-3333-4444-555555555555"

func firstRecord(uuid, text string) string {
	return `{"type":"user","uuid":"` + uuid + `","sessionId":"` + sessionID + `","timestamp":"2026-12-11T09:00:00Z","cwd":"/workspace/demo","message":{"role":"user","content":"` + text + `"}}`
}

func writeTranscript(t *testing.T, root, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newAdapter(t *testing.T, root string) *Adapter {
	t.Helper()
	adapter, err := New(Options{SessionDir: root})
	if err != nil {
		t.Fatalf("new Claude Code adapter: %v", err)
	}
	return adapter
}

func TestDiscoverFindsJSONLWithSessionIDAndSkipsUnknownFiles(t *testing.T) {
	root := t.TempDir()
	path := writeTranscript(t, root, "project/transcript.jsonl", firstRecord("u-1", "hello"))
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A JSONL file whose first line has no sessionId is not a Claude session.
	writeTranscript(t, root, "unknown.jsonl", `{"type":"user","uuid":"x","message":{"role":"user","content":"hi"}}`)

	sessions, err := newAdapter(t, root).Discover(context.Background())
	if err != nil {
		t.Fatalf("discover Claude Code sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("discovered sessions = %d, want 1: %+v", len(sessions), sessions)
	}
	if sessions[0].AgentID != AgentID || sessions[0].SessionID != sessionID || sessions[0].SourceID != path {
		t.Fatalf("unexpected session ref: %+v", sessions[0])
	}
	if sessions[0].Metadata["workspace_path"] != "/workspace/demo" {
		t.Fatalf("missing workspace metadata: %+v", sessions[0].Metadata)
	}
}

func TestReadIncrementallyIncludesFirstRecordAndDetectsRewrites(t *testing.T) {
	root := t.TempDir()
	path := writeTranscript(t, root, "transcript.jsonl", firstRecord("u-1", "question"))
	adapter := newAdapter(t, root)
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: path}

	first, err := adapter.Read(context.Background(), ref, contract.Cursor{})
	if err != nil {
		t.Fatalf("initial read: %v", err)
	}
	if len(first.Records) != 1 || first.Records[0].RecordID != "u-1" {
		t.Fatalf("unexpected first batch: %+v", first.Records)
	}
	if first.SourceFingerprint == "" {
		t.Fatal("source fingerprint is required")
	}

	appended := `{"type":"assistant","uuid":"a-1","sessionId":"` + sessionID + `","timestamp":"2026-12-11T09:01:00Z","message":{"role":"assistant","content":[{"type":"text","text":"answer"}]}}`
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
	if len(second.Records) != 1 || second.Records[0].RecordID != "a-1" {
		t.Fatalf("unexpected second batch: %+v", second.Records)
	}
	if second.SourceFingerprint != first.SourceFingerprint {
		t.Fatalf("fingerprint changed across append: %q -> %q", first.SourceFingerprint, second.SourceFingerprint)
	}

	rewritten := strings.Replace(firstRecord("u-1", "question"), "question", "tampered", 1)
	writeTranscript(t, root, "transcript.jsonl", rewritten, appended)
	_, err = adapter.Read(context.Background(), ref, first.Records[0].CursorAfter)
	if !errors.Is(err, contract.ErrSourceChanged) {
		t.Fatalf("rewrite error = %v, want ErrSourceChanged", err)
	}
}

func TestReadRejectsSessionOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	writeTranscript(t, filepath.Dir(outside), filepath.Base(outside), firstRecord("u-1", "hello"))
	_, err := newAdapter(t, root).Read(context.Background(), contract.SessionRef{
		AgentID: AgentID, SessionID: sessionID, SourceID: outside,
	}, contract.Cursor{})
	if err == nil {
		t.Fatal("source outside configured root should be rejected")
	}
}

func TestNormalizeExtractsVisibleTextAndSkipsSensitiveBlocks(t *testing.T) {
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: "/tmp/transcript.jsonl"}
	payload := []byte(`{"type":"assistant","uuid":"a-2","sessionId":"` + sessionID + `","timestamp":"2026-12-11T09:02:00Z","cwd":"/workspace/demo","message":{"role":"assistant","content":[{"type":"text","text":"Visible answer"},{"type":"thinking","thinking":"private reasoning"},{"type":"image","source":{"data":"BASE64-SECRET"}},{"type":"tool_use","input":{"path":"/private/file"}}]}}`)
	events, err := newAdapter(t, t.TempDir()).Normalize(context.Background(), ref, contract.RawRecord{RecordID: "a-2", Payload: payload})
	if err != nil {
		t.Fatalf("normalize assistant message: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	event := events[0]
	if event.EventID != sessionID+":a-2" || event.EventType != "message.assistant" || event.Actor != "assistant" {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.Content != "Visible answer" {
		t.Fatalf("content = %q", event.Content)
	}
	for _, secret := range []string{"private reasoning", "BASE64-SECRET", "/private/file"} {
		if strings.Contains(event.Content, secret) {
			t.Fatalf("sensitive block %q leaked", secret)
		}
	}
	if event.Source.RecordID != "a-2" || event.Source.URI != "agent://claude-code/session/"+sessionID {
		t.Fatalf("unexpected source locator: %+v", event.Source)
	}
}

func TestNormalizeHandlesSummaryAndSkipsUnknownTypes(t *testing.T) {
	adapter := newAdapter(t, t.TempDir())
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: "/tmp/transcript.jsonl"}
	events, err := adapter.Normalize(context.Background(), ref, contract.RawRecord{
		RecordID: "s-1",
		Payload:  []byte(`{"type":"summary","uuid":"s-1","sessionId":"` + sessionID + `","timestamp":"2026-12-11T09:03:00Z","summary":"Compacted context"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].EventType != "session.summary" || events[0].Content != "Compacted context" {
		t.Fatalf("unexpected summary event: %+v", events)
	}
	events, err = adapter.Normalize(context.Background(), ref, contract.RawRecord{
		RecordID: "p-1",
		Payload:  []byte(`{"type":"progress","uuid":"p-1","sessionId":"` + sessionID + `","timestamp":"2026-12-11T09:03:00Z"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("unknown type should be skipped: %+v", events)
	}
}

func TestAdapterDoesNotModifySessionSource(t *testing.T) {
	root := t.TempDir()
	path := writeTranscript(t, root, "transcript.jsonl", firstRecord("u-1", "read only"))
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
		t.Fatal("Claude Code adapter modified the source transcript")
	}
}

func TestDiscoverFiltersByWorkspaceAllowlist(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(root, "allowed.jsonl")
	writeTranscript(t, root, "allowed.jsonl", firstRecord("u-1", "hello"))
	other := strings.Replace(firstRecord("u-2", "hi"), "/workspace/demo", "/workspace/other", 1)
	writeTranscript(t, root, "other.jsonl", other)
	adapter, err := New(Options{SessionDir: root, WorkspacePaths: []string{"/workspace/demo"}})
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := adapter.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].SourceID != allowed {
		t.Fatalf("unexpected allowlist result: %+v", sessions)
	}
}

func TestRecordPayloadIsJSONDecodableFixture(t *testing.T) {
	var decoded map[string]any
	if err := json.Unmarshal([]byte(firstRecord("u-1", "hello")), &decoded); err != nil {
		t.Fatalf("fixture is not valid JSON: %v", err)
	}
	if decoded["sessionId"] != sessionID {
		t.Fatalf("unexpected fixture session id: %v", decoded["sessionId"])
	}
}
