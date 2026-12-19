package sqlitecore

import (
	"context"
	"database/sql"
	"errors"
)

// WorkerCursor is a persisted scan cursor for the Background Worker.
type WorkerCursor struct {
	Name   string
	Value  string
}

// GetWorkerCursor returns the persisted cursor value, or "" if unseen.
func (s *Store) GetWorkerCursor(ctx context.Context, name string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT cursor_value FROM worker_cursor WHERE name=?`, name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) { return "", nil }
	if err != nil { return "", err }
	return value, nil
}

// SetWorkerCursor upserts the persisted cursor value.
func (s *Store) SetWorkerCursor(ctx context.Context, name, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO worker_cursor(name, cursor_value, updated_at) VALUES(?,?,strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		 ON CONFLICT(name) DO UPDATE SET cursor_value=excluded.cursor_value, updated_at=excluded.updated_at`, name, value)
	return err
}
