package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/agent/contract"
)

const sessionID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func headerLine(cwd string) string {
	return `{"timestamp":"2026-12-12T10:00:00Z","type":"session_meta","payload":{"id":"` + sessionID + `","timestamp":"2026-12-12T10:00:00Z","cwd":"` + cwd + `","originator":"codex_cli_rs"}}`
}

func userMessage(text string) string {
	return `{"timestamp":"2026-12-12T10:01:00Z","type":"event_msg","payload":{"type":"user_message","message":"` + text + `","images":[]}}`
}

func writeRollout(t *testing.T, root, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(root, name)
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
		t.Fatalf("new Codex adapter: %v", err)
	}
	return adapter
}

func TestDiscoverRequiresSessionMetaAndIgnoresOtherFiles(t *testing.T) {
	root := t.TempDir()
	path := writeRollout(t, root, "2026/12/12/rollout-1.jsonl", headerLine("/workspace/demo"), userMessage("hello"))
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeRollout(t, root, "2026/12/12/other.jsonl", `{"timestamp":"2026-12-12T10:00:00Z","type":"turn_context","payload":{"cwd":"/workspace/demo"}}`)

	sessions, err := newAdapter(t, root).Discover(context.Background())
	if err != nil {
		t.Fatalf("discover Codex sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].SessionID != sessionID || sessions[0].SourceID != path {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}
	if sessions[0].AgentID != AgentID || sessions[0].Metadata["workspace_path"] != "/workspace/demo" {
		t.Fatalf("unexpected session ref: %+v", sessions[0])
	}
}

func TestReadIncrementalSkipsHeaderAndDetectsRewrites(t *testing.T) {
	root := t.TempDir()
	path := writeRollout(t, root, "rollout.jsonl", headerLine("/workspace/demo"), userMessage("question"))
	adapter := newAdapter(t, root)
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: path}

	first, err := adapter.Read(context.Background(), ref, contract.Cursor{})
	if err != nil {
		t.Fatalf("initial read: %v", err)
	}
	if len(first.Records) != 1 {
		t.Fatalf("expected one data record (header skipped): %+v", first.Records)
	}
	if !strings.Contains(string(first.Records[0].Payload), "user_message") {
		t.Fatalf("unexpected first payload: %s", first.Records[0].Payload)
	}
	if first.SourceFingerprint == "" {
		t.Fatal("source fingerprint is required")
	}

	assistant := `{"timestamp":"2026-12-12T10:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]}}`
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(assistant + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := adapter.Read(context.Background(), ref, first.Records[0].CursorAfter)
	if err != nil {
		t.Fatalf("incremental read: %v", err)
	}
	if len(second.Records) != 1 || second.SourceFingerprint != first.SourceFingerprint {
		t.Fatalf("unexpected second batch: %+v / %q", second.Records, second.SourceFingerprint)
	}

	writeRollout(t, root, "rollout.jsonl", headerLine("/workspace/other"), userMessage("question"), assistant)
	_, err = adapter.Read(context.Background(), ref, first.Records[0].CursorAfter)
	if !errors.Is(err, contract.ErrSourceChanged) {
		t.Fatalf("rewrite error = %v, want ErrSourceChanged", err)
	}
}

func TestReadRejectsSourceOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	writeRollout(t, filepath.Dir(outside), filepath.Base(outside), headerLine("/workspace/demo"), userMessage("hello"))
	_, err := newAdapter(t, root).Read(context.Background(), contract.SessionRef{
		AgentID: AgentID, SessionID: sessionID, SourceID: outside,
	}, contract.Cursor{})
	if err == nil {
		t.Fatal("source outside configured root should be rejected")
	}
}

func TestNormalizeEventMessageAndResponseItem(t *testing.T) {
	adapter := newAdapter(t, t.TempDir())
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: "/tmp/rollout.jsonl"}
	events, err := adapter.Normalize(context.Background(), ref, contract.RawRecord{RecordID: "r-user", Payload: []byte(userMessage("question"))})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].EventType != "message.user" || events[0].Content != "question" {
		t.Fatalf("unexpected user event: %+v", events)
	}
	response := `{"timestamp":"2026-12-12T10:03:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Visible answer"},{"type":"reasoning","text":"private reasoning"},{"type":"function_call","arguments":{"path":"/private/file"}}]}}`
	events, err = adapter.Normalize(context.Background(), ref, contract.RawRecord{RecordID: "r-response", Payload: []byte(response)})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].EventType != "message.assistant" || events[0].Content != "Visible answer" {
		t.Fatalf("unexpected response event: %+v", events)
	}
	for _, secret := range []string{"private reasoning", "/private/file"} {
		if strings.Contains(events[0].Content, secret) {
			t.Fatalf("sensitive block %q leaked", secret)
		}
	}
	if events[0].Source.RecordID != "r-response" || events[0].Source.URI != "agent://codex/session/"+sessionID {
		t.Fatalf("unexpected source locator: %+v", events[0].Source)
	}
}

func TestNormalizeSkipsMetadataRecords(t *testing.T) {
	adapter := newAdapter(t, t.TempDir())
	ref := contract.SessionRef{AgentID: AgentID, SessionID: sessionID, SourceID: "/tmp/rollout.jsonl"}
	for _, payload := range []string{
		headerLine("/workspace/demo"),
		`{"timestamp":"2026-12-12T10:03:00Z","type":"turn_context","payload":{"cwd":"/workspace/demo","model":"gpt"}}`,
		`{"timestamp":"2026-12-12T10:03:00Z","type":"response_item","payload":{"type":"function_call","name":"exec"}}`,
	} {
		events, err := adapter.Normalize(context.Background(), ref, contract.RawRecord{RecordID: "meta", Payload: []byte(payload)})
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 0 {
			t.Fatalf("metadata record should be skipped: %s -> %+v", payload, events)
		}
	}
}

func TestAdapterDoesNotModifySource(t *testing.T) {
	root := t.TempDir()
	path := writeRollout(t, root, "rollout.jsonl", headerLine("/workspace/demo"), userMessage("read only"))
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
		t.Fatal("Codex adapter modified the source rollout")
	}
}
