package sqlitecore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/ports"
)

const timestampLayout = time.RFC3339Nano

func formatTime(t time.Time) string { return t.UTC().Format(timestampLayout) }

func parseTime(raw sql.NullString) *time.Time {
	if !raw.Valid || raw.String == "" { return nil }
	t, err := time.Parse(timestampLayout, raw.String)
	if err != nil { return nil }
	return &t
}

func marshalStringSlice(v []string) ([]byte, error) {
	if v == nil { v = []string{} }
	return json.Marshal(v)
}

func marshalStringMap(v map[string]string) ([]byte, error) {
	if v == nil { v = map[string]string{} }
	return json.Marshal(v)
}

func decodeStringSlice(raw []byte) ([]string, error) {
	var value []string
	if len(raw) == 0 { return []string{}, nil }
	if err := json.Unmarshal(raw, &value); err != nil { return nil, fmt.Errorf("decode string list: %w", err) }
	if value == nil { value = []string{} }
	return value, nil
}

func decodeStringMap(raw []byte) (map[string]string, error) {
	var value map[string]string
	if len(raw) == 0 { return map[string]string{}, nil }
	if err := json.Unmarshal(raw, &value); err != nil { return nil, fmt.Errorf("decode string map: %w", err) }
	if value == nil { value = map[string]string{} }
	return value, nil
}

func notFound(resource string) error {
	return fmt.Errorf("%w: %s", ports.ErrNotFound, resource)
}

func normalizeCreatedAt(createdAt, updatedAt time.Time) (time.Time, time.Time) {
	now := time.Now().UTC()
	if createdAt.IsZero() { createdAt = now }
	if updatedAt.IsZero() { updatedAt = createdAt }
	return createdAt.UTC(), updatedAt.UTC()
}

func nullTime(t *time.Time) any {
	if t == nil { return nil }
	return formatTime(*t)
}

func scanTime(raw sql.NullString) (*time.Time, error) {
	if !raw.Valid || raw.String == "" { return nil, nil }
	t, err := time.Parse(timestampLayout, raw.String)
	if err != nil { return nil, fmt.Errorf("parse timestamp %q: %w", raw.String, err) }
	return &t, nil
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// nullString turns an empty string into SQL NULL (optional columns).
func nullString(v string) any { if v == "" { return nil }; return v }
