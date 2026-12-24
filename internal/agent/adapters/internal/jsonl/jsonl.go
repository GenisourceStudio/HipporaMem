// Package jsonl provides small, dependency-free helpers shared by the
// read-only JSONL session adapters (Claude Code, Codex and Cursor).
//
// A JSONL session is treated as an append-only byte stream. A cursor records
// both the byte offset after the last consumed newline and the SHA-256 digest
// of the whole prefix. This lets an adapter distinguish a benign append from a
// rewrite/truncation of already-consumed records without ever reading raw
// payloads into Core storage.
package jsonl

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hippora/internal/agent/contract"
)

// Cursor is the durable resume position. Offset is the byte offset just after
// the last consumed newline and PrefixSHA256 digests bytes [0, Offset).
type Cursor struct {
	Offset       int64  `json:"offset"`
	PrefixSHA256 string `json:"prefix_sha256"`
}

// EncodeCursor serializes a cursor for storage in contract.Cursor.Value.
func EncodeCursor(offset int64, prefixHash string) (string, error) {
	if offset <= 0 {
		return "", errors.New("JSONL cursor offset must be positive")
	}
	if _, err := hex.DecodeString(prefixHash); err != nil || len(prefixHash) != 64 {
		return "", errors.New("JSONL cursor prefix hash must be 64 hex characters")
	}
	encoded, err := json.Marshal(Cursor{Offset: offset, PrefixSHA256: prefixHash})
	if err != nil {
		return "", fmt.Errorf("encode JSONL cursor: %w", err)
	}
	return string(encoded), nil
}

// DecodeCursor parses and validates a previously stored cursor.
func DecodeCursor(value string) (Cursor, error) {
	var cursor Cursor
	if err := json.Unmarshal([]byte(value), &cursor); err != nil {
		return Cursor{}, errors.New("invalid JSONL cursor")
	}
	if cursor.Offset <= 0 {
		return Cursor{}, errors.New("invalid JSONL cursor offset")
	}
	if _, err := hex.DecodeString(cursor.PrefixSHA256); err != nil || len(cursor.PrefixSHA256) != 64 {
		return Cursor{}, errors.New("invalid JSONL cursor prefix hash")
	}
	return cursor, nil
}

// ReadCompleteLine reads one newline-terminated line bounded by maxBytes. A
// trailing partial line (mid-write) is reported as io.EOF so callers never
// advance a durable cursor past an incomplete JSON record.
func ReadCompleteLine(reader *bufio.Reader, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errors.New("maximum JSONL record size must be positive")
	}
	line := make([]byte, 0, min(maxBytes, 4096))
	for {
		chunk, err := reader.ReadSlice('\n')
		if len(line)+len(chunk) > maxBytes {
			return nil, fmt.Errorf("JSONL record exceeds %d bytes", maxBytes)
		}
		line = append(line, chunk...)
		if err == nil {
			if len(line) == 0 || line[len(line)-1] != '\n' {
				return nil, io.EOF
			}
			return line, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		return nil, err
	}
}

// TrimNewline removes the line terminator from a complete JSONL line.
func TrimNewline(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return line
}

// ReadFirstLine returns the first complete line of path. It is used during
// discovery to detect a supported session format without loading the file.
func ReadFirstLine(path string, maxBytes int) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return ReadCompleteLine(bufio.NewReader(file), maxBytes)
}

// SourceFingerprint returns a stable identity for one session file instance.
// The first line is hashed so a rewrite of the session start is detected even
// when the session ID and path stay the same. Appends do not change it.
func SourceFingerprint(path, sessionID string, firstLine []byte) string {
	firstSum := sha256.Sum256(firstLine)
	sum := sha256.Sum256([]byte(path + "\x00" + sessionID + "\x00" + hex.EncodeToString(firstSum[:])))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CopyStringMap clones a string map. It returns nil for an empty map so
// normalized events do not carry accidental empty metadata.
func CopyStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

// ValidateFirstFunc inspects the first complete line of a session file and
// returns its stable session ID, or an error when the format is unsupported.
type ValidateFirstFunc func(firstLine []byte) (string, error)

// RecordIDFunc derives a stable, unique ID for one raw record. offset is the
// byte offset immediately after the record's newline and index is its ordinal
// within the current read batch.
type RecordIDFunc func(sessionID string, line []byte, offset int64, index int) (string, error)

// Options configures one incremental JSONL read.
type Options struct {
	Path          string
	CursorValue   string
	MaxBytes      int
	MaxRecords    int
	IncludeFirst  bool // first line is a data record, not a metadata-only header
	ValidateFirst ValidateFirstFunc
	RecordID      RecordIDFunc
}

// Result is the output of one bounded incremental JSONL read.
type Result struct {
	Records     []contract.RawRecord
	Fingerprint string
}

// Read performs one bounded incremental read of an append-only JSONL session.
func Read(ctx context.Context, opts Options) (Result, error) {
	if opts.Path == "" {
		return Result{}, errors.New("JSONL session path is required")
	}
	if opts.MaxBytes <= 0 || opts.MaxRecords <= 0 {
		return Result{}, errors.New("JSONL read limits must be positive")
	}
	if opts.ValidateFirst == nil {
		return Result{}, errors.New("JSONL first-line validator is required")
	}
	file, err := os.Open(opts.Path)
	if err != nil {
		return Result{}, fmt.Errorf("open JSONL session: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return Result{}, fmt.Errorf("stat JSONL session: %w", err)
	}
	firstLine, err := ReadCompleteLine(bufio.NewReader(file), opts.MaxBytes)
	if err != nil {
		return Result{}, fmt.Errorf("read JSONL session header: %w", err)
	}
	sessionID, err := opts.ValidateFirst(firstLine)
	if err != nil {
		return Result{}, err
	}
	headerEnd := int64(len(firstLine))
	fingerprint := SourceFingerprint(opts.Path, sessionID, firstLine)

	hasher := sha256.New()
	var offset int64
	var pending []byte
	if opts.CursorValue == "" {
		if opts.IncludeFirst {
			pending = firstLine
		} else {
			_, _ = hasher.Write(firstLine)
			offset = headerEnd
		}
	} else {
		saved, err := DecodeCursor(opts.CursorValue)
		if err != nil {
			return Result{}, err
		}
		if saved.Offset < headerEnd || saved.Offset > info.Size() {
			return Result{}, fmt.Errorf("%w: JSONL cursor offset is outside the session file", contract.ErrSourceChanged)
		}
		var lastByte [1]byte
		if _, err := file.ReadAt(lastByte[:], saved.Offset-1); err != nil || lastByte[0] != '\n' {
			return Result{}, fmt.Errorf("%w: JSONL cursor is not at a record boundary", contract.ErrSourceChanged)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return Result{}, fmt.Errorf("seek JSONL session: %w", err)
		}
		if _, err := io.CopyN(hasher, file, saved.Offset); err != nil {
			return Result{}, fmt.Errorf("%w: cannot verify JSONL prefix: %v", contract.ErrSourceChanged, err)
		}
		if hex.EncodeToString(hasher.Sum(nil)) != saved.PrefixSHA256 {
			return Result{}, fmt.Errorf("%w: JSONL session prefix changed", contract.ErrSourceChanged)
		}
		offset = saved.Offset
	}

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return Result{}, fmt.Errorf("seek JSONL session: %w", err)
	}
	reader := bufio.NewReader(file)
	if pending != nil {
		// The first line is delivered from pending, so skip it in the reader to
		// avoid returning the same record twice.
		if _, err := ReadCompleteLine(reader, opts.MaxBytes); err != nil {
			return Result{}, fmt.Errorf("skip JSONL session header: %w", err)
		}
	}
	records := make([]contract.RawRecord, 0, opts.MaxRecords)
	for len(records) < opts.MaxRecords {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		line := pending
		pending = nil
		if line == nil {
			line, err = ReadCompleteLine(reader, opts.MaxBytes)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return Result{}, fmt.Errorf("read JSONL record: %w", err)
			}
		}
		offset += int64(len(line))
		_, _ = hasher.Write(line)
		recordID := ""
		if opts.RecordID != nil {
			recordID, err = opts.RecordID(sessionID, line, offset, len(records))
			if err != nil {
				return Result{}, err
			}
		}
		if recordID == "" {
			recordID = fmt.Sprintf("%s:%d", sessionID, offset)
		}
		cursorAfter, err := EncodeCursor(offset, hex.EncodeToString(hasher.Sum(nil)))
		if err != nil {
			return Result{}, err
		}
		records = append(records, contract.RawRecord{
			RecordID:    recordID,
			Payload:     TrimNewline(line),
			CursorAfter: contract.Cursor{Value: cursorAfter},
		})
	}
	return Result{Records: records, Fingerprint: fingerprint}, nil
}

// ResolveWithinRoot returns the symlink-resolved path and verifies it stays
// inside the symlink-resolved session root.
func ResolveWithinRoot(root, sourceID string) (string, error) {
	if strings.TrimSpace(sourceID) == "" {
		return "", errors.New("JSONL session SourceID is required")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve JSONL session root: %w", err)
	}
	absolute, err := filepath.Abs(sourceID)
	if err != nil {
		return "", fmt.Errorf("resolve JSONL session SourceID: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve JSONL session file: %w", err)
	}
	if !IsWithin(resolvedRoot, resolved) {
		return "", errors.New("JSONL session file is outside the configured session directory")
	}
	return resolved, nil
}

// IsWithin reports whether target is inside (or equal to) root.
func IsWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
