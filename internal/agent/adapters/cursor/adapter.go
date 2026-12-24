// Package cursor adapts Cursor agent transcript JSONL files to the HipporaMem
// Unified Session Event contract.
//
// Supported layout (conservative detection):
//
//	~/.cursor/projects/<encoded-workspace>/agent-transcripts/<session-id>.jsonl
//
// Cursor stores one message object per line. HipporaMem recognizes files whose
// first complete line is a JSON object with a non-empty "role" and visible
// text. The session ID is the transcript filename (without .jsonl). Only user,
// assistant and tool roles are normalized; all other roles and unknown record
// shapes are skipped. Raw payloads are never copied into normalized events.
package cursor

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
const AgentID = "cursor"

const sourceFormat = "cursor"

// Options configures Cursor session discovery.
type Options struct {
	// SessionDir overrides the default ~/.cursor/projects root. "~" is expanded.
	SessionDir     string
	MaxRecords     int
	MaxRecordBytes int
	// WorkspacePaths is an optional exact allowlist for session cwd values.
	WorkspacePaths []string
}

// Adapter is a read-only Cursor transcript adapter.
type Adapter struct {
	sessionDir     string
	maxRecords     int
	maxRecordBytes int
	workspacePaths map[string]struct{}
}

type entry struct {
	ID         string          `json:"id"`
	SessionID  string          `json:"sessionId"`
	SessionID2 string          `json:"session_id"`
	Role       string          `json:"role"`
	Type       string          `json:"type"`
	CWD        string          `json:"cwd"`
	Timestamp  json.RawMessage `json:"timestamp"`
	Content    json.RawMessage `json:"content"`
	Text       string          `json:"text"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// New constructs a Cursor adapter rooted at the local projects directory.
func New(opts Options) (*Adapter, error) {
	root := strings.TrimSpace(opts.SessionDir)
	if root == "" {
		current, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("resolve current user home: %w", err)
		}
		root = filepath.Join(current.HomeDir, ".cursor", "projects")
	} else if root == "~" || strings.HasPrefix(root, "~/") {
		current, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("expand Cursor session directory: %w", err)
		}
		root = filepath.Join(current.HomeDir, strings.TrimPrefix(root, "~/"))
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve Cursor session directory: %w", err)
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
			return nil, fmt.Errorf("Cursor workspace allowlist path %q must be absolute", value)
		}
		allowlist[filepath.Clean(value)] = struct{}{}
	}
	return allowlist, nil
}

// Name returns the AgentAdapter contract name.
func (a *Adapter) Name() string { return AgentID }

// Discover finds supported Cursor transcript files without modifying them.
func (a *Adapter) Discover(ctx context.Context) ([]contract.SessionRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(a.sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []contract.SessionRef{}, nil
		}
		return nil, fmt.Errorf("stat Cursor session directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("Cursor session path is not a directory: %s", a.sessionDir)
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
		first, err := decodeLine(line)
		if err != nil || !supportedRole(first.Role) {
			return nil
		}
		if _, err := extractText(first); err != nil {
			return nil
		}
		if !a.workspaceAllowed(first.CWD) {
			return nil
		}
		sessionID := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if sessionID == "" {
			return nil
		}
		sessions = append(sessions, contract.SessionRef{
			AgentID: AgentID, SessionID: sessionID, SourceID: absolute,
			Metadata: map[string]string{
				"workspace_path": first.CWD,
				"source_format":  sourceFormat,
			},
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("discover Cursor sessions: %w", err)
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
			first, err := decodeLine(line)
			if err != nil || !supportedRole(first.Role) {
				return "", errors.New("unsupported Cursor session header")
			}
			explicitID := first.SessionID
			if explicitID == "" {
				explicitID = first.SessionID2
			}
			if explicitID != "" && explicitID != ref.SessionID {
				return "", fmt.Errorf("%w: Cursor session identity no longer matches %s", contract.ErrSourceChanged, path)
			}
			return ref.SessionID, nil
		},
		RecordID: func(sessionID string, line []byte, offset int64, index int) (string, error) {
			var item entry
			if err := json.Unmarshal(line, &item); err != nil {
				return "", fmt.Errorf("decode Cursor record at byte %d: %w", offset-int64(len(line)), err)
			}
			if item.ID != "" {
				return item.ID, nil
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
	item, err := decodeLine(record.Payload)
	if err != nil {
		return nil, fmt.Errorf("decode Cursor record %s: %w", record.RecordID, err)
	}
	if !supportedRole(item.Role) {
		return nil, nil
	}
	text, err := extractText(item)
	if err != nil {
		return nil, fmt.Errorf("extract Cursor message text: %w", err)
	}
	content := strings.TrimSpace(text)
	if content == "" {
		return nil, nil
	}
	eventType := "message." + item.Role
	actor := item.Role
	if item.Role == "tool" {
		eventType = "tool.result"
		actor = "tool"
	}
	occurredAt, err := parseTimestamp(item.Timestamp)
	if err != nil {
		return nil, fmt.Errorf("parse Cursor timestamp: %w", err)
	}
	metadata := jsonl.CopyStringMap(ref.Metadata)
	if metadata == nil {
		metadata = map[string]string{}
	}
	metadata["cursor.role"] = item.Role
	metadata["source_format"] = sourceFormat
	if item.Type != "" {
		metadata["cursor.type"] = item.Type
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
			Metadata: map[string]string{"agent": AgentID, "entry_type": item.Role},
		},
		Metadata: metadata,
	}
	return []contract.SessionEvent{event}, nil
}

func decodeLine(payload []byte) (entry, error) {
	var item entry
	if err := json.Unmarshal(jsonl.TrimNewline(payload), &item); err != nil {
		return entry{}, err
	}
	return item, nil
}

func supportedRole(role string) bool {
	return role == "user" || role == "assistant" || role == "tool"
}

func extractText(item entry) (string, error) {
	if len(item.Content) == 0 || string(item.Content) == "null" {
		return item.Text, nil
	}
	if item.Content[0] == '"' {
		var value string
		if err := json.Unmarshal(item.Content, &value); err != nil {
			return "", err
		}
		return value, nil
	}
	var blocks []textBlock
	if err := json.Unmarshal(item.Content, &blocks); err != nil {
		// Some Cursor versions store a plain object rather than a block array.
		var object textBlock
		if objectErr := json.Unmarshal(item.Content, &object); objectErr != nil {
			return "", err
		}
		return object.Text, nil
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

func parseTimestamp(raw json.RawMessage) (time.Time, error) {
	if len(raw) == 0 || string(raw) == "null" {
		// Cursor does not always include a timestamp. A zero value is preserved
		// rather than inventing a wall-clock time at read time.
		return time.Time{}, nil
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return time.Time{}, err
		}
		if value == "" {
			return time.Time{}, nil
		}
		return time.Parse(time.RFC3339Nano, value)
	}
	var millis int64
	if err := json.Unmarshal(raw, &millis); err != nil {
		return time.Time{}, fmt.Errorf("unsupported timestamp %s: %w", string(raw), err)
	}
	return time.UnixMilli(millis).UTC(), nil
}

func sourceURI(sessionID string) string {
	return "agent://cursor/session/" + url.PathEscape(sessionID)
}
