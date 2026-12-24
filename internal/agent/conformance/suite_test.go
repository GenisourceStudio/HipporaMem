package conformance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/agent/adapters/claudecode"
	"hippora/internal/agent/adapters/codex"
	"hippora/internal/agent/adapters/cursor"
	"hippora/internal/agent/adapters/pi"
	"hippora/internal/agent/conformance"
	"hippora/internal/agent/contract"
)

func writeLines(t *testing.T, path string, lines ...string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func rewriteFile(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// --- Pi fixture -----------------------------------------------------------

type piFixture struct {
	header string
	seed   string
}

func (f piFixture) Scenario() string { return "pi" }
func (f piFixture) AgentID() string  { return pi.AgentID }
func (f piFixture) NewAdapter(t *testing.T, root string) contract.AgentAdapter {
	adapter, err := pi.New(pi.Options{SessionDir: root})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}
func (f piFixture) Seed(t *testing.T, root string) contract.SessionRef {
	path := writeLines(t, filepath.Join(root, "session.jsonl"), f.header, f.seed)
	return contract.SessionRef{AgentID: pi.AgentID, SessionID: "session-123", SourceID: path}
}
func (f piFixture) Append(t *testing.T, ref contract.SessionRef, marker string) {
	file, err := os.OpenFile(ref.SourceID, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"type":"message","id":"appended","timestamp":"2026-12-10T08:02:00Z","message":{"role":"assistant","content":"` + marker + `"}}`
	if _, err := file.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
func (f piFixture) RewritePrefix(t *testing.T, ref contract.SessionRef) {
	changed := strings.Replace(f.header, "/tmp/project", "/tmp/rewritten", 1)
	rewriteFile(t, ref.SourceID, changed, f.seed)
}
func (f piFixture) UnknownRecord(recordID string) contract.RawRecord {
	return contract.RawRecord{RecordID: recordID, Payload: []byte(`{"type":"model_change","id":"` + recordID + `","timestamp":"2026-12-10T08:03:00Z"}`)}
}
func (f piFixture) ConfinesReadsToRoot() bool { return true }

// --- Claude Code fixture -------------------------------------------------

type claudeFixture struct {
	seed string
}

func (f claudeFixture) Scenario() string { return "claude_code" }
func (f claudeFixture) AgentID() string  { return claudecode.AgentID }
func (f claudeFixture) NewAdapter(t *testing.T, root string) contract.AgentAdapter {
	adapter, err := claudecode.New(claudecode.Options{SessionDir: root})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}
func (f claudeFixture) Seed(t *testing.T, root string) contract.SessionRef {
	path := writeLines(t, filepath.Join(root, "projects", "demo", "session.jsonl"), f.seed)
	return contract.SessionRef{AgentID: claudecode.AgentID, SessionID: "claude-session-123", SourceID: path}
}
func (f claudeFixture) Append(t *testing.T, ref contract.SessionRef, marker string) {
	file, err := os.OpenFile(ref.SourceID, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"type":"assistant","uuid":"appended","sessionId":"claude-session-123","timestamp":"2026-12-11T09:01:00Z","message":{"role":"assistant","content":"` + marker + `"}}`
	if _, err := file.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
func (f claudeFixture) RewritePrefix(t *testing.T, ref contract.SessionRef) {
	rewriteFile(t, ref.SourceID, strings.Replace(f.seed, "conformance-seed", "rewritten", 1))
}
func (f claudeFixture) UnknownRecord(recordID string) contract.RawRecord {
	return contract.RawRecord{RecordID: recordID, Payload: []byte(`{"type":"progress","uuid":"` + recordID + `","sessionId":"claude-session-123","timestamp":"2026-12-11T09:02:00Z"}`)}
}
func (f claudeFixture) ConfinesReadsToRoot() bool { return true }

// --- Codex fixture -------------------------------------------------------

type codexFixture struct {
	header string
	seed   string
}

func (f codexFixture) Scenario() string { return "codex" }
func (f codexFixture) AgentID() string  { return codex.AgentID }
func (f codexFixture) NewAdapter(t *testing.T, root string) contract.AgentAdapter {
	adapter, err := codex.New(codex.Options{SessionDir: root})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}
func (f codexFixture) Seed(t *testing.T, root string) contract.SessionRef {
	path := writeLines(t, filepath.Join(root, "2026", "12", "12", "rollout.jsonl"), f.header, f.seed)
	return contract.SessionRef{AgentID: codex.AgentID, SessionID: "codex-session-123", SourceID: path}
}
func (f codexFixture) Append(t *testing.T, ref contract.SessionRef, marker string) {
	file, err := os.OpenFile(ref.SourceID, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"timestamp":"2026-12-12T10:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + marker + `"}]}}`
	if _, err := file.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
func (f codexFixture) RewritePrefix(t *testing.T, ref contract.SessionRef) {
	changed := strings.Replace(f.header, "/workspace/conformance", "/workspace/rewritten", 1)
	rewriteFile(t, ref.SourceID, changed, f.seed)
}
func (f codexFixture) UnknownRecord(recordID string) contract.RawRecord {
	return contract.RawRecord{RecordID: recordID, Payload: []byte(`{"timestamp":"2026-12-12T10:03:00Z","type":"turn_context","payload":{"cwd":"/tmp"}}`)}
}
func (f codexFixture) ConfinesReadsToRoot() bool { return true }

// --- Cursor fixture ------------------------------------------------------

type cursorFixture struct {
	seed string
}

func (f cursorFixture) Scenario() string { return "cursor" }
func (f cursorFixture) AgentID() string  { return cursor.AgentID }
func (f cursorFixture) NewAdapter(t *testing.T, root string) contract.AgentAdapter {
	adapter, err := cursor.New(cursor.Options{SessionDir: root})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}
func (f cursorFixture) Seed(t *testing.T, root string) contract.SessionRef {
	path := writeLines(t, filepath.Join(root, "agent-transcripts", "cursor-session-123.jsonl"), f.seed)
	return contract.SessionRef{AgentID: cursor.AgentID, SessionID: "cursor-session-123", SourceID: path}
}
func (f cursorFixture) Append(t *testing.T, ref contract.SessionRef, marker string) {
	file, err := os.OpenFile(ref.SourceID, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"id":"appended","role":"assistant","timestamp":"2026-12-13T11:01:00Z","content":[{"type":"text","text":"` + marker + `"}]}`
	if _, err := file.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
func (f cursorFixture) RewritePrefix(t *testing.T, ref contract.SessionRef) {
	rewriteFile(t, ref.SourceID, strings.Replace(f.seed, "conformance-seed", "rewritten", 1))
}
func (f cursorFixture) UnknownRecord(recordID string) contract.RawRecord {
	return contract.RawRecord{RecordID: recordID, Payload: []byte(`{"id":"` + recordID + `","role":"system","content":"ignore"}`)}
}
func (f cursorFixture) ConfinesReadsToRoot() bool { return true }

// --- Suite application ---------------------------------------------------

func TestAgentAdapterConformance(t *testing.T) {
	conformance.Run(t, piFixture{
		header: `{"type":"session","version":3,"id":"session-123","timestamp":"2026-12-10T08:00:00Z","cwd":"/tmp/project"}`,
		seed:   `{"type":"message","id":"seed","timestamp":"2026-12-10T08:01:00Z","message":{"role":"user","content":"conformance-seed"}}`,
	})
	conformance.Run(t, claudeFixture{
		seed: `{"type":"user","uuid":"seed","sessionId":"claude-session-123","timestamp":"2026-12-11T09:00:00Z","cwd":"/workspace/conformance","message":{"role":"user","content":"conformance-seed"}}`,
	})
	conformance.Run(t, codexFixture{
		header: `{"timestamp":"2026-12-12T10:00:00Z","type":"session_meta","payload":{"id":"codex-session-123","timestamp":"2026-12-12T10:00:00Z","cwd":"/workspace/conformance"}}`,
		seed:   `{"timestamp":"2026-12-12T10:01:00Z","type":"event_msg","payload":{"type":"user_message","message":"conformance-seed","images":[]}}`,
	})
	conformance.Run(t, cursorFixture{
		seed: `{"id":"seed","role":"user","cwd":"/workspace/conformance","timestamp":"2026-12-13T11:00:00Z","content":[{"type":"text","text":"conformance-seed"}]}`,
	})
}
