// Package sqlite implements the storage.Store Port against a SQLite database
// (docs 06 §2, §9). It is the initial Desktop adapter. The Cognitive Core
// depends only on the storage Port, never on this concrete implementation.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"hippora/internal/storage"
)

// Store is the SQLite-backed storage.Store implementation.
type Store struct {
	db *sql.DB
}

// sqlExecutor is implemented by both *sql.DB and *sql.Tx.
type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Open opens (creating if needed) the SQLite database at path, runs pending
// migrations, and returns a ready Store.
func Open(ctx context.Context, path string) (*Store, error) {
	inMemory := isInMemory(path)
	if !inMemory && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, fmt.Errorf("create sqlite data directory %q: %w", dir, err)
			}
		}
	}

	// An in-memory database lives inside a single connection: every new
	// connection to ":memory:" gets its OWN empty database, so a pool with
	// more than one connection would see "no such table" as soon as two
	// goroutines query concurrently. Pin the pool to one connection for
	// in-memory paths; file-backed databases keep normal pooling.
	if isInMemory(path) {
		path = "file::memory:?cache=private"
	}
	path = withSQLitePragmas(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	if isInMemory(path) {
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
	}

	// SQLite is a single-writer database; WAL mode gives us better concurrency
	// for the online/background split (docs 10 §9).
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable wal: %w", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}

	return s, nil
}

// withSQLitePragmas applies connection-local settings to every pooled SQLite
// connection. A PRAGMA issued through *sql.DB affects only one connection.
func withSQLitePragmas(path string) string {
	separator := "?"
	if strings.Contains(path, "?") { separator = "&" }
	return path + separator + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
}

// isInMemory reports whether path refers to an in-memory SQLite database.
func isInMemory(path string) bool {
	return path == ":memory:" || strings.HasPrefix(path, "file::memory:") ||
		strings.Contains(path, "mode=memory")
}

// Close releases the database handle.
func (s *Store) Close() error { return s.db.Close() }

// BackupTo writes a consistent snapshot of the SQLite database to dest using
// VACUUM INTO, which is safe under WAL mode (docs 11 §14).
func (s *Store) BackupTo(ctx context.Context, dest string) error {
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return fmt.Errorf("backup to %q: %w", dest, err)
	}
	return nil
}

// Memories returns the memory repository.
func (s *Store) Memories() storage.MemoryRepository { return &memoryRepo{db: s.db} }

// Versions returns the memory-version repository.
func (s *Store) Versions() storage.MemoryVersionRepository { return &versionRepo{db: s.db} }

// Sources returns the source repository.
func (s *Store) Sources() storage.SourceRepository { return &sourceRepo{db: s.db} }

// Events returns the event repository.
func (s *Store) Events() storage.EventRepository { return &eventRepo{db: s.db} }

// Jobs returns the job repository.
func (s *Store) Jobs() storage.JobRepository { return &jobRepo{db: s.db} }

// Entities returns the entity repository.
func (s *Store) Entities() storage.EntityRepository { return &entityRepo{db: s.db} }

// Relations returns the relation repository.
func (s *Store) Relations() storage.RelationRepository { return &relationRepo{db: s.db} }

// Transactions returns the transaction manager.
func (s *Store) Transactions() storage.TransactionManager { return &txManager{db: s.db} }

func (t *tx) Memories() storage.MemoryRepository { return &memoryRepo{db: t.sqlTx} }
func (t *tx) Versions() storage.MemoryVersionRepository { return &versionRepo{db: t.sqlTx} }
func (t *tx) Sources() storage.SourceRepository { return &sourceRepo{db: t.sqlTx} }
func (t *tx) Events() storage.EventRepository { return &eventRepo{db: t.sqlTx} }
func (t *tx) Jobs() storage.JobRepository { return &jobRepo{db: t.sqlTx} }
func (t *tx) SummaryPending() storage.SummaryPendingRepository {
	return &summaryPendingRepo{db: t.sqlTx}
}

// tx is the concrete storage.Tx implementation backed by a *sql.Tx.
type tx struct {
	ctx context.Context
	*txSQL
}

// txSQL carries the raw *sql.Tx for internal use by repository methods.
type txSQL struct {
	sqlTx *sql.Tx
}

func (t *tx) Context() context.Context { return t.ctx }

type txManager struct{ db *sql.DB }

// InTx runs fn inside a transaction, committing on success and rolling back on
// error.
func (tm *txManager) InTx(ctx context.Context, fn func(storage.Tx) error) error {
	sqlTx, err := tm.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	handle := &tx{ctx: ctx, txSQL: &txSQL{sqlTx: sqlTx}}

	if err := fn(handle); err != nil {
		_ = sqlTx.Rollback()
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// helper helpers -------------------------------------------------------------

func notFound(resource string) error { return &storage.ErrNotFound{Resource: resource} }

// marshalMetadata encodes a metadata map to JSON, returning nil for empty maps.
func marshalMetadata(m map[string]any) ([]byte, error) {
	if len(m) == 0 {
		return nil, nil
	}
	return json.Marshal(m)
}

// unmarshalMetadata decodes JSON metadata into a fresh map.
func unmarshalMetadata(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// DB exposes the underlying handle for diagnostics and tests that need direct
// SQL access (e.g. verifying job status). Repositories remain the normal API.
func (s *Store) DB() *sql.DB { return s.db }
