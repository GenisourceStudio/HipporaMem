package jsonl

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/agent/contract"
)

func TestCursorRoundTripAndValidation(t *testing.T) {
	encoded, err := EncodeCursor(128, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCursor(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Offset != 128 || decoded.PrefixSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("unexpected decoded cursor: %+v", decoded)
	}
	for _, invalid := range []string{``, `{}`, `{"offset":0,"prefix_sha256":"` + strings.Repeat("a", 64) + `"}`, `{"offset":1,"prefix_sha256":"zz"}`} {
		if _, err := DecodeCursor(invalid); err == nil {
			t.Fatalf("invalid cursor accepted: %s", invalid)
		}
	}
}

func TestReadCompleteLineBoundsAndPartialTail(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("first\npartial"))
	line, err := ReadCompleteLine(reader, 32)
	if err != nil || string(line) != "first\n" {
		t.Fatalf("first line = %q, err = %v", line, err)
	}
	if _, err := ReadCompleteLine(reader, 32); !errors.Is(err, io.EOF) {
		t.Fatalf("partial final line error = %v, want io.EOF", err)
	}
	if _, err := ReadCompleteLine(bufio.NewReader(strings.NewReader(strings.Repeat("x", 16)+"\n")), 8); err == nil {
		t.Fatal("oversized line should be rejected")
	}
}

func TestReadIncrementalAndDetectPrefixRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	first := `{"id":"1","text":"one"}`
	second := `{"id":"2","text":"two"}`
	write := func(lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	validate := func(line []byte) (string, error) {
		if !strings.Contains(string(line), `"id"`) {
			return "", errors.New("unsupported header")
		}
		return "session-1", nil
	}
	write(first, second)
	result, err := Read(context.Background(), Options{
		Path: path, MaxBytes: 1024, MaxRecords: 2, IncludeFirst: true, ValidateFirst: validate,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 2 || result.Fingerprint == "" {
		t.Fatalf("unexpected result: %+v", result)
	}

	// Append-only growth reuses the same fingerprint and resumes at the cursor.
	third := `{"id":"3","text":"three"}`
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(third + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	continued, err := Read(context.Background(), Options{
		Path: path, CursorValue: result.Records[1].CursorAfter.Value,
		MaxBytes: 1024, MaxRecords: 2, IncludeFirst: true, ValidateFirst: validate,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(continued.Records) != 1 || continued.Fingerprint != result.Fingerprint {
		t.Fatalf("unexpected continued read: %+v", continued)
	}

	write(strings.Replace(first, "one", "changed", 1), second, third)
	_, err = Read(context.Background(), Options{
		Path: path, CursorValue: result.Records[1].CursorAfter.Value,
		MaxBytes: 1024, MaxRecords: 2, IncludeFirst: true, ValidateFirst: validate,
	})
	if !errors.Is(err, contract.ErrSourceChanged) {
		t.Fatalf("rewrite error = %v, want ErrSourceChanged", err)
	}
}

func TestResolveWithinRootRejectsEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveWithinRoot(root, outside); err == nil {
		t.Fatal("path outside root should be rejected")
	}
	inside := filepath.Join(root, "inside.jsonl")
	if err := os.WriteFile(inside, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveWithinRoot(root, inside); err != nil {
		t.Fatalf("path inside root rejected: %v", err)
	}
}
