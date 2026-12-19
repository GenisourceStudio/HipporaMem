// Package codex adapts OpenAI Codex CLI rollout JSONL files to the HipporaMem
// Unified Session Event contract.
//
// Supported layout (conservative detection):
//
//	~/.codex/sessions/<year>/<month>/<day>/rollout-<...>.jsonl
//
// The first complete line must be a "session_meta" event with a non-empty
// payload.id. Only user_message / agent_message event_msg records and user /
// assistant response_item messages with text blocks are normalized. Metadata
// events, reasoning, tool calls and other payloads are skipped. Raw payloads
// are never copied into normalized events.
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hippora/internal/agent/adapters/internal/jsonl"
	"hippora/internal/agent/contract"
)

// AgentID is the stable agent identity reported by this adapter.
const AgentID = "codex"

const sourceFormat = "codex"

// Options configures Codex session discovery.
type Options struct {
	// SessionDir overrides the default ~/.codex/sessions root. "~" is expanded.
	SessionDir     string
	MaxRecords     int
	MaxRecordBytes int
	// WorkspacePaths is an optional exact allowlist for session_meta cwd.
	WorkspacePaths []string
}

// Adapter is a read-only Codex rollout adapter.
type Adapter struct {
	sessionDir     string
	maxRecords     int
	maxRecordBytes int
	workspacePaths map[string]struct{}
}

type sessionMeta struct {
	ID   string `json:"id"`
	CWD  string `json:"cwd"`
	Type string `json:"type"`
}

type firstLine struct {
	Type    string      `json:"type"`
	Payload sessionMeta `json:"payload"`
}

type entry struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Payload   struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Message string          `json:"message"`
		Content json.RawMessage `json:"content"`
	} `json:"payload"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// New constructs a Codex adapter rooted at the local sessions directory.
func New(opts Options) (*Adapter, error) {
	root := strings.TrimSpace(opts.SessionDir)
	if root == "" {
		current, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("resolve current user home: %w", err)
		}
		root = filepath.Join(current.HomeDir, ".codex", "sessions")
	} else if root == "~" || strings.HasPrefix(root, "~/") {
		current, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("expand Codex session directory: %w", err)
		}
		root = filepath.Join(current.HomeDir, strings.TrimPrefix(root, "~/"))
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve Codex session directory: %w", err)
	}
	if opts.MaxRecords <= 0 {
		opts.MaxRecords = 256
	}
	if opts.MaxRecordBytes <= 0 {
		opts.MaxRecordBytes = 4 << 20
	}
	allowlist, err := normalizeWorkspacePaths(opts.WorkspacePaths)
	if err != nil {
		return nil, err
	}
	return &Adapter{
		sessionDir: absolute, maxRecords: opts.MaxRecords,
		maxRecordBytes: opts.MaxRecordBytes, workspacePaths: allowlist,
	}, nil
}

func normalizeWorkspacePaths(paths []string) (map[string]struct{}, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	allowlist := make(map[string]struct{}, len(paths))
	for _, value := range paths {
		value = strings.TrimSpace(value)
		if value == "" || !filepath.IsAbs(value) {
			return nil, fmt.Errorf("Codex workspace allowlist path %q must be absolute", value)
		}
		allowlist[filepath.Clean(value)] = struct{}{}
	}
	return allowlist, nil
}

// Name returns the AgentAdapter contract name.
func (a *Adapter) Name() string { return AgentID }

// Discover finds supported Codex rollout files without modifying them.
func (a *Adapter) Discover(ctx context.Context) ([]contract.SessionRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(a.sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []contract.SessionRef{}, nil
		}
		return nil, fmt.Errorf("stat Codex session directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("Codex session path is not a directory: %s", a.sessionDir)
	}
	sessions := make([]contract.SessionRef, 0)
	err = filepath.WalkDir(a.sessionDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".jsonl" || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		line, err := jsonl.ReadFirstLine(absolute, a.maxRecordBytes)
		if err != nil {
			return nil
		}
		header, err := decodeFirstLine(line)
		if err != nil || header.Type != "session_meta" || header.Payload.ID == "" {
			return nil
		}
		if !a.workspaceAllowed(header.Payload.CWD) {
			return nil
		}
		sessions = append(sessions, contract.SessionRef{
			AgentID: AgentID, SessionID: header.Payload.ID, SourceID: absolute,
			Metadata: map[string]string{
				"workspace_path": header.Payload.CWD,
				"source_format":  sourceFormat,
			},
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("discover Codex sessions: %w", err)
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].SourceID < sessions[j].SourceID })
	return sessions, nil
}

func (a *Adapter) workspaceAllowed(cwd string) bool {
	if len(a.workspacePaths) == 0 {
		return true
	}
	cwd = strings.TrimSpace(cwd)
	if !filepath.IsAbs(cwd) {
		return false
	}
	_, ok := a.workspacePaths[filepath.Clean(cwd)]
	return ok
}

// Read returns one bounded incremental batch with a stable source fingerprint.
func (a *Adapter) Read(ctx context.Context, ref contract.SessionRef, cursor contract.Cursor) (contract.ReadBatch, error) {
	if ref.AgentID != AgentID {
		return contract.ReadBatch{}, fmt.Errorf("unsupported AgentID %q", ref.AgentID)
	}
	path, err := jsonl.ResolveWithinRoot(a.sessionDir, ref.SourceID)
	if err != nil {
		return contract.ReadBatch{}, err
	}
	result, err := jsonl.Read(ctx, jsonl.Options{
		Path: path, CursorValue: cursor.Value,
		MaxBytes: a.maxRecordBytes, MaxRecords: a.maxRecords,
		ValidateFirst: func(line []byte) (string, error) {
			header, err := decodeFirstLine(line)
			if err != nil {
				return "", fmt.Errorf("read Codex session header: %w", err)
			}
			if header.Type != "session_meta" || header.Payload.ID == "" {
				return "", errors.New("unsupported Codex session header")
			}
			if header.Payload.ID != ref.SessionID {
				return "", fmt.Errorf("%w: Codex session identity no longer matches %s", contract.ErrSourceChanged, path)
			}
			return header.Payload.ID, nil
		},
	})
	if err != nil {
		return contract.ReadBatch{}, err
	}
	return contract.ReadBatch{Records: result.Records, SourceFingerprint: result.Fingerprint}, nil
}

// Normalize converts one raw record into at most one in-memory SessionEvent.
func (a *Adapter) Normalize(_ context.Context, ref contract.SessionRef, record contract.RawRecord) ([]contract.SessionEvent, error) {
	var item entry
	if err := json.Unmarshal(record.Payload, &item); err != nil {
		return nil, fmt.Errorf("decode Codex record %s: %w", record.RecordID, err)
	}
	content := ""
	actor := ""
	eventType := ""
	payloadType := ""
	switch item.Type {
	case "event_msg":
		switch item.Payload.Type {
		case "user_message":
			content = item.Payload.Message
			actor = "user"
			eventType = "message.user"
			payloadType = item.Payload.Type
		case "agent_message":
			content = item.Payload.Message
			actor = "assistant"
			eventType = "message.assistant"
			payloadType = item.Payload.Type
		default:
			return nil, nil
		}
	case "response_item":
		if item.Payload.Type != "message" {
			return nil, nil
		}
		role := item.Payload.Role
		if role != "user" && role != "assistant" {
			return nil, nil
		}
		text, err := extractText(item.Payload.Content)
		if err != nil {
			return nil, fmt.Errorf("extract Codex message text: %w", err)
		}
		content = text
		actor = role
		eventType = "message." + role
		payloadType = item.Payload.Type
	default:
		// session_meta, turn_context, reasoning, token_count, function calls and
		// other rollout events carry no durable conversation text.
		return nil, nil
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, nil
	}
	occurredAt, err := time.Parse(time.RFC3339Nano, item.Timestamp)
	if err != nil {
		return nil, fmt.Errorf("parse Codex timestamp %q: %w", item.Timestamp, err)
	}
	metadata := jsonl.CopyStringMap(ref.Metadata)
	if metadata == nil {
		metadata = map[string]string{}
	}
	metadata["codex.type"] = item.Type
	metadata["codex.payload_type"] = payloadType
	metadata["source_format"] = sourceFormat
	event := contract.SessionEvent{
		EventID:    ref.SessionID + ":" + record.RecordID,
		AgentID:    ref.AgentID,
		SessionID:  ref.SessionID,
		EventType:  eventType,
		Actor:      actor,
		Content:    content,
		OccurredAt: occurredAt,
		Source: contract.SourceLocator{
			URI: sourceURI(ref.SessionID), RecordID: record.RecordID,
			Metadata: map[string]string{"agent": AgentID, "entry_type": item.Type},
		},
		Metadata: metadata,
	}
	return []contract.SessionEvent{event}, nil
}

func decodeFirstLine(line []byte) (firstLine, error) {
	var header firstLine
	if err := json.Unmarshal(jsonl.TrimNewline(line), &header); err != nil {
		return firstLine{}, err
	}
	return header, nil
}

func extractText(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", err
		}
		return value, nil
	}
	var blocks []textBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", err
	}
	var builder strings.Builder
	for _, block := range blocks {
		// Only input_text / output_text / text blocks are durable text. Tool
		// call arguments and reasoning payloads are deliberately excluded.
		if (block.Type == "input_text" || block.Type == "output_text" || block.Type == "text") && block.Text != "" {
			if builder.Len() > 0 {
				builder.WriteString("\n")
			}
			builder.WriteString(block.Text)
		}
	}
	return builder.String(), nil
}

func sourceURI(sessionID string) string {
	return "agent://codex/session/" + url.PathEscape(sessionID)
}
