// Package ux holds small transport-neutral helpers shared by the Core UX CLIs
// (UX-001..UX-006). Every helper here is read-only with respect to Core data:
// it never opens a Core database for writing and never mutates configuration.
package ux

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"
)

// UsageError marks command-line argument errors so CLIs can exit 2 for bad
// invocation and 1 for runtime failures.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// Usage builds a UsageError from a format string.
func Usage(format string, args ...any) error {
	return &UsageError{Message: fmt.Sprintf(format, args...)}
}

// IsUsage reports whether err is a command-line usage error.
func IsUsage(err error) bool {
	var target *UsageError
	return errors.As(err, &target)
}

// WriteJSON writes an indented, HTML-escaping-free JSON document followed by a
// newline. Map keys are emitted in sorted order by encoding/json, which keeps
// CLI output stable across runs.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// WriteJSONFile writes the same document to a private (0600) file.
func WriteJSONFile(path string, v any) error {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, v); err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("output path is required")
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

// JSONString renders the same document as a string, for CLIs that need to
// write either to stdout or to a file.
func JSONString(v any) (string, error) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, v); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// TruncateContent bounds a Memory body for CLI display. A negative limit means
// "keep the full content"; zero means omit the content entirely. The returned
// bool reports whether the body was shortened.
func TruncateContent(content string, limit int) (string, bool) {
	if limit < 0 {
		return content, false
	}
	if limit == 0 {
		return "", false
	}
	if utf8.RuneCountInString(content) <= limit {
		return content, false
	}
	runes := []rune(content)
	return string(runes[:limit]), true
}
