// Package claudecode adapts Claude Code's read-only local JSONL transcripts to
// the HipporaMem Unified Session Event contract.
//
// Supported layout (conservative detection):
//
//	~/.claude/projects/<encoded-workspace>/<session-id>.jsonl
//
// Every line is a JSON object. HipporaMem only recognizes files whose first
// complete line contains a non-empty "sessionId" string. Records with a
// recognized "type" (user / assistant / summary) and text content are
// normalized; unknown types, thinking blocks, images and tool-call arguments
// are skipped. Raw payloads are never copied into normalized events.
package claudecode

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
const AgentID = "claude_code"

const sourceFormat = "claude_code"

// Options configures Claude Code session discovery.
type Options struct {
	// SessionDir overrides the default ~/.claude/projects root. "~" is expanded.
	SessionDir     string
	MaxRecords     int
	MaxRecordBytes int
	// WorkspacePaths is an optional exact allowlist for session cwd values.
	// An empty list preserves unrestricted discovery.
	WorkspacePaths []string
}

// Adapter is a read-only Claude Code session adapter.
type Adapter struct {
	sessionDir     string
	maxRecords     int
	maxRecordBytes int
	workspacePaths map[string]struct{}
}

type firstLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	UUID      string `json:"uuid"`
	Timestamp string `json:"timestamp"`
	CWD       string `json:"cwd"`
}

type entry struct {
	Type      string `json:"type"`
	UUID      string `json:"uuid"`
	SessionID string `json:"sessionId"`
	Timestamp string `json:"timestamp"`
	CWD       string `json:"cwd"`
	Summary   string `json:"summary"`
	Message   *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// New constructs a Claude Code adapter rooted at the local projects directory.
func New(opts Options) (*Adapter, error) {
	root := strings.TrimSpace(opts.SessionDir)
	if root == "" {
		current, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("resolve current user home: %w", err)
		}
		root = filepath.Join(current.HomeDir, ".claude", "projects")
	} else if root == "~" || strings.HasPrefix(root, "~/") {
		current, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("expand Claude Code session directory: %w", err)
		}
		root = filepath.Join(current.HomeDir, strings.TrimPrefix(root, "~/"))
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve Claude Code session directory: %w", err)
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
			return nil, fmt.Errorf("Claude Code workspace allowlist path %q must be absolute", value)
		}
		allowlist[filepath.Clean(value)] = struct{}{}
	}
	return allowlist, nil
}

// Name returns the AgentAdapter contract name.
func (a *Adapter) Name() string { return AgentID }

// Discover finds supported Claude Code transcript files without modifying them.
func (a *Adapter) Discover(ctx context.Context) ([]contract.SessionRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(a.sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []contract.SessionRef{}, nil
		}
		return nil, fmt.Errorf("stat Claude Code session directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("Claude Code session path is not a directory: %s", a.sessionDir)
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
			// A file that is still being written is skipped; it becomes
			// discoverable on a later pass once a complete line exists.
			return nil
		}
		header, err := decodeFirstLine(line)
		if err != nil || header.SessionID == "" {
			return nil
		}
		if !a.workspaceAllowed(header.CWD) {
			return nil
		}
		sessions = append(sessions, contract.SessionRef{
			AgentID: AgentID, SessionID: header.SessionID, SourceID: absolute,
			Metadata: map[string]string{
				"workspace_path": header.CWD,
				"source_format":  sourceFormat,
			},
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("discover Claude Code sessions: %w", err)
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
		IncludeFirst: true,
		ValidateFirst: func(line []byte) (string, error) {
			header, err := decodeFirstLine(line)
			if err != nil {
				return "", fmt.Errorf("read Claude Code session header: %w", err)
			}
			if header.SessionID == "" {
				return "", errors.New("Claude Code session header has no sessionId")
			}
			if header.SessionID != ref.SessionID {
				return "", fmt.Errorf("%w: Claude Code session identity no longer matches %s", contract.ErrSourceChanged, path)
			}
			return header.SessionID, nil
		},
		RecordID: func(sessionID string, line []byte, offset int64, index int) (string, error) {
			var meta firstLine
			if err := json.Unmarshal(line, &meta); err != nil {
				return "", fmt.Errorf("decode Claude Code record at byte %d: %w", offset-int64(len(line)), err)
			}
			if meta.UUID != "" {
				return meta.UUID, nil
			}
			return fmt.Sprintf("%s:%d", sessionID, offset), nil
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
		return nil, fmt.Errorf("decode Claude Code entry %s: %w", record.RecordID, err)
	}
	content := ""
	actor := ""
	eventType := ""
	switch item.Type {
	case "user", "assistant":
		if item.Message == nil {
			return nil, nil
		}
		text, err := extractText(item.Message.Content)
		if err != nil {
			return nil, fmt.Errorf("extract Claude Code message text: %w", err)
		}
		content = strings.TrimSpace(text)
		actor = item.Message.Role
		if actor == "" {
			actor = item.Type
		}
		if actor != "user" && actor != "assistant" {
			return nil, nil
		}
		eventType = "message." + actor
	case "summary":
		content = strings.TrimSpace(item.Summary)
		actor = "assistant"
		eventType = "session.summary"
	default:
		// system notifications, progress updates, result/status records and
		// file-history snapshots carry no durable conversation text.
		return nil, nil
	}
	if content == "" {
		return nil, nil
	}
	occurredAt, err := time.Parse(time.RFC3339Nano, item.Timestamp)
	if err != nil {
		return nil, fmt.Errorf("parse Claude Code timestamp %q: %w", item.Timestamp, err)
	}
	metadata := jsonl.CopyStringMap(ref.Metadata)
	if metadata == nil {
		metadata = map[string]string{}
	}
	metadata["claude_code.type"] = item.Type
	metadata["source_format"] = sourceFormat
	if item.UUID != "" {
		metadata["claude_code.uuid"] = item.UUID
	}
	if item.CWD != "" {
		metadata["claude_code.cwd"] = item.CWD
	}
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
		if block.Type == "text" && block.Text != "" {
			if builder.Len() > 0 {
				builder.WriteString("\n")
			}
			builder.WriteString(block.Text)
		}
	}
	return builder.String(), nil
}

func sourceURI(sessionID string) string {
	return "agent://claude-code/session/" + url.PathEscape(sessionID)
}
