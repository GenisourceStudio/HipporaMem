package sqlite

import "time"

const timeRFC3339Nano = time.RFC3339Nano

// nowISO returns the current UTC time in RFC3339 (SQLite TEXT-compatible).
func nowISO() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// fmtTime formats a time pointer for SQLite, returning nil when the pointer is
// nil.
func fmtTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// parseTime parses a SQLite TEXT timestamp, returning nil for empty strings.
func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		// Fall back to a coarser parse; stored values are always RFC3339Nano.
		t, err = time.Parse(time.RFC3339, s)
		if err != nil {
			return nil
		}
	}
	return &t
}
