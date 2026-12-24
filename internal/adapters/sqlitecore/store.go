// Package sqlitecore implements the Core Storage Port using SQLite.
package sqlitecore

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Store struct { db *sql.DB }

type transaction struct { q sqlExecutor }

func Open(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" { return nil, fmt.Errorf("sqlite database path is required") }
	inMemory := path == ":memory:" || strings.HasPrefix(path, "file::memory:") || strings.Contains(path, "mode=memory")
	if !inMemory && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil { return nil, fmt.Errorf("create database directory: %w", err) }
		}
	}
	dsn := path
	if path == ":memory:" { dsn = "file::memory:?cache=private" }
	sep := "?"
	if strings.Contains(dsn, "?") { sep = "&" }
	dsn += sep + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil { return nil, fmt.Errorf("open core sqlite: %w", err) }
	if inMemory {
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
	} else {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(4)
	}
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); return nil, fmt.Errorf("ping core sqlite: %w", err) }
	if err := rejectLegacyDatabase(ctx, db); err != nil { _ = db.Close(); return nil, err }
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable SQLite WAL: %w", err)
	}
	if !inMemory && !strings.HasPrefix(path, "file:") {
		if err := os.Chmod(path, 0o600); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("restrict Core database file permissions: %w", err)
		}
	}
	s := &Store{db: db}
	if err := s.Migrate(ctx); err != nil { _ = db.Close(); return nil, err }
	return s, nil
}

// OpenReadOnly opens an existing Core database without running migrations,
// changing journal mode, or changing file permissions. SQLite rejects writes
// through the returned Store connection.
func OpenReadOnly(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" { return nil, fmt.Errorf("sqlite database path is required") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve Core database path: %w", err) }
	info, err := os.Stat(absolute)
	if err != nil { return nil, fmt.Errorf("stat Core database: %w", err) }
	if !info.Mode().IsRegular() { return nil, fmt.Errorf("Core database path must be a regular file") }

	u := url.URL{Scheme:"file", Path:absolute}
	query := url.Values{}
	query.Set("mode", "ro")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = query.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil { return nil, fmt.Errorf("open Core SQLite read-only: %w", err) }
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); return nil, fmt.Errorf("ping Core SQLite read-only: %w", err) }
	if err := rejectLegacyDatabase(ctx, db); err != nil { _ = db.Close(); return nil, err }
	hasCore, err := hasTable(ctx, db, "core_schema_migrations")
	if err != nil { _ = db.Close(); return nil, err }
	if !hasCore { _ = db.Close(); return nil, fmt.Errorf("database is not an initialized HipporaMem Core database") }
	return &Store{db:db}, nil
}

func rejectLegacyDatabase(ctx context.Context, db *sql.DB) error {
	hasCore, err := hasTable(ctx, db, "core_schema_migrations")
	if err != nil { return err }
	if hasCore { return nil }
	for _, name := range []string{"schema_migrations", "events", "jobs", "memory_versions", "summary_pending", "summaries"} {
		exists, err := hasTable(ctx, db, name)
		if err != nil { return err }
		if exists {
			return fmt.Errorf("incompatible prototype database detected (table %q); use a fresh database path; Core refactor does not migrate old data", name)
		}
	}
	exists, err := hasTable(ctx, db, "memories")
	if err != nil { return err }
	if exists { return fmt.Errorf("database already contains a non-Core memories table; use a fresh database path") }
	return nil
}

func hasTable(ctx context.Context, q sqlExecutor, name string) (bool, error) {
	var count int
	err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count)
	if err != nil { return false, fmt.Errorf("inspect SQLite table %q: %w", name, err) }
	return count > 0, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error { return migrate(ctx, s.db) }

func (s *Store) WithinTransaction(ctx context.Context, fn func(ports.Transaction) error) error {
	if fn == nil { return fmt.Errorf("transaction callback is required") }
	conn, err := s.db.Conn(ctx)
	if err != nil { return fmt.Errorf("acquire Core SQLite connection: %w", err) }
	defer conn.Close()

	// These PRAGMAs are connection-local. Set them on the exact connection
	// before beginning the write transaction.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return fmt.Errorf("enable foreign keys on Core connection: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err != nil {
		return fmt.Errorf("configure Core busy timeout: %w", err)
	}
	// BEGIN IMMEDIATE acquires the SQLite writer reservation before any
	// repository reads occur. This avoids deferred read-to-write lock upgrade
	// failures when multiple goroutines concurrently write through one Store.
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin immediate Core transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	if err := fn(&transaction{q: conn}); err != nil { return err }
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit Core transaction: %w", err)
	}
	committed = true
	return nil
}

func (s *Store) Memories() ports.MemoryRepository { return &memoryRepository{q: s.db} }
func (s *Store) Relations() ports.RelationRepository { return &relationRepository{q: s.db} }
func (s *Store) Operations() ports.OperationRepository { return &operationRepository{q: s.db} }

func (t *transaction) Memories() ports.MemoryRepository { return &memoryRepository{q: t.q} }
func (t *transaction) Relations() ports.RelationRepository { return &relationRepository{q: t.q} }
func (t *transaction) Operations() ports.OperationRepository { return &operationRepository{q: t.q} }

func (s *Store) CreateMemory(ctx context.Context, m domain.Memory) error {
	return s.WithinTransaction(ctx, func(tx ports.Transaction) error { return tx.Memories().CreateMemory(ctx, m) })
}
func (s *Store) GetMemory(ctx context.Context, id domain.MemoryID) (domain.Memory, error) {
	return s.Memories().GetMemory(ctx, id)
}
func (s *Store) SearchMemories(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return s.Memories().SearchMemories(ctx, request)
}
func (s *Store) SearchMemoriesByEntity(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return (&memoryRepository{q:s.db}).SearchMemoriesByEntity(ctx, request)
}
func (s *Store) SearchMemoriesByTag(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return (&memoryRepository{q:s.db}).SearchMemoriesByTag(ctx, request)
}
func (s *Store) SearchRecentMemories(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return (&memoryRepository{q:s.db}).SearchRecentMemories(ctx, request)
}
func (s *Store) ListMemoriesForVectorIndex(ctx context.Context, afterID domain.MemoryID, limit int) ([]domain.Memory, error) {
	return s.Memories().ListMemoriesForVectorIndex(ctx, afterID, limit)
}
func (s *Store) UpdateMemory(ctx context.Context, m domain.Memory) error {
	return s.WithinTransaction(ctx, func(tx ports.Transaction) error { return tx.Memories().UpdateMemory(ctx, m) })
}
func (s *Store) CreateRelation(ctx context.Context, r domain.MemoryRelation) error {
	return s.WithinTransaction(ctx, func(tx ports.Transaction) error { return tx.Relations().CreateRelation(ctx, r) })
}
func (s *Store) GetRelation(ctx context.Context, id domain.RelationID) (domain.MemoryRelation, error) {
	return s.Relations().GetRelation(ctx, id)
}
func (s *Store) ListRelationsFrom(ctx context.Context, id domain.MemoryID, limit int) ([]domain.MemoryRelation, error) {
	return s.Relations().ListRelationsFrom(ctx, id, limit)
}
func (s *Store) ListRelationsTo(ctx context.Context, id domain.MemoryID, limit int) ([]domain.MemoryRelation, error) {
	return s.Relations().ListRelationsTo(ctx, id, limit)
}
func (s *Store) AppendOperation(ctx context.Context, o domain.MemoryOperation) error {
	return s.WithinTransaction(ctx, func(tx ports.Transaction) error { return tx.Operations().AppendOperation(ctx, o) })
}
func (s *Store) FindOperationByIdempotencyKey(ctx context.Context, key string) (domain.MemoryOperation, error) {
	return s.Operations().FindOperationByIdempotencyKey(ctx, key)
}

func (s *Store) UpdateRelation(ctx context.Context, r domain.MemoryRelation) error { return s.Relations().(*relationRepository).UpdateRelation(ctx, r) }
func (s *Store) DeleteRelation(ctx context.Context, id domain.RelationID) error { return s.Relations().(*relationRepository).DeleteRelation(ctx, id) }
func (s *Store) ListRelationsByType(ctx context.Context, kind domain.RelationType, after domain.RelationID, limit int) ([]domain.MemoryRelation, error) {
	return s.Relations().(*relationRepository).ListRelationsByType(ctx, kind, after, limit)
}

var _ ports.CoreStorage = (*Store)(nil)
var _ ports.Transaction = (*transaction)(nil)
