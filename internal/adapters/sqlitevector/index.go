// Package sqlitevector implements the VectorIndex Port in a schema namespace
// owned by the optional vector-index adapter, not by Core.
package sqlitevector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type Index struct{ db *sql.DB }

func Open(ctx context.Context, databasePath string) (*Index, error) {
	path := strings.TrimSpace(databasePath)
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") {
		return nil, errors.New("SQLite Vector Index requires the file-backed Core database path")
	}
	if _, err := filepath.Abs(path); err != nil {
		return nil, fmt.Errorf("resolve Core database path: %w", err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open SQLite Vector Index: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping SQLite Vector Index: %w", err)
	}
	if err := requireCoreSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable SQLite Vector Index WAL: %w", err)
	}
	index := &Index{db: db}
	if err := index.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return index, nil
}

// OpenReadOnly opens an existing Vector Index without migrations, WAL changes,
// or writes. It is intended for evaluation and inspection against a stable DB.
func OpenReadOnly(ctx context.Context, databasePath string) (*Index, error) {
	path := strings.TrimSpace(databasePath)
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") {
		return nil, errors.New("read-only SQLite Vector Index requires an existing file-backed Core database path")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve Core database path: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, fmt.Errorf("stat Core database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Core database path must be an existing regular file")
	}
	fileURL := url.URL{Scheme: "file", Path: absolute}
	query := url.Values{}
	query.Set("mode", "ro")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout(5000)")
	fileURL.RawQuery = query.Encode()

	db, err := sql.Open("sqlite", fileURL.String())
	if err != nil {
		return nil, fmt.Errorf("open SQLite Vector Index read-only: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping SQLite Vector Index read-only: %w", err)
	}
	if err := requireCoreSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	for _, table := range []string{"vector_index_schema_migrations", "memory_vectors"} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("inspect Vector Index table %q: %w", table, err)
		}
		if count == 0 {
			_ = db.Close()
			return nil, fmt.Errorf("SQLite Vector Index is not initialized; missing table %q", table)
		}
	}
	var version int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM vector_index_schema_migrations").Scan(&version); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("read Vector Index schema version: %w", err)
	}
	if version != 1 {
		_ = db.Close()
		return nil, fmt.Errorf("unsupported read-only Vector Index schema version %d (want 1)", version)
	}
	return &Index{db: db}, nil
}

func requireCoreSchema(ctx context.Context, db *sql.DB) error {
	for _, table := range []string{"core_schema_migrations", "memories"} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count); err != nil {
			return fmt.Errorf("inspect Core table %q for Vector Index: %w", table, err)
		}
		if count == 0 {
			return fmt.Errorf("SQLite Vector Index requires an initialized Core database; missing table %q", table)
		}
	}
	return nil
}

func (ix *Index) migrate(ctx context.Context) error {
	const migrationTable = "CREATE TABLE IF NOT EXISTS vector_index_schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)"
	if _, err := ix.db.ExecContext(ctx, migrationTable); err != nil {
		return fmt.Errorf("create Vector Index migration table: %w", err)
	}
	var current int
	if err := ix.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM vector_index_schema_migrations").Scan(&current); err != nil {
		return fmt.Errorf("read Vector Index schema version: %w", err)
	}
	const latest = 1
	if current > latest {
		return fmt.Errorf("Vector Index schema version %d is newer than supported version %d", current, latest)
	}
	if current == 0 {
		tx, err := ix.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin Vector Index migration: %w", err)
		}
		ddl := "CREATE TABLE memory_vectors (" +
			"memory_id TEXT NOT NULL REFERENCES memories(id) ON DELETE CASCADE," +
			"embedding_model TEXT NOT NULL CHECK(length(embedding_model)>0)," +
			"vector_payload BLOB NOT NULL CHECK(length(vector_payload)>0)," +
			"memory_updated_at TEXT NOT NULL," +
			"indexed_at TEXT NOT NULL," +
			"PRIMARY KEY(memory_id,embedding_model))"
		if _, err = tx.ExecContext(ctx, ddl); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("create memory_vectors: %w", err)
		}
		if _, err = tx.ExecContext(ctx, "CREATE INDEX idx_memory_vectors_model ON memory_vectors(embedding_model,memory_id)"); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("index memory_vectors: %w", err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO vector_index_schema_migrations(version,applied_at) VALUES(1,?)", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record Vector Index migration: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit Vector Index migration: %w", err)
		}
	}
	return nil
}

// PutIfCurrent persists a derived vector only if the canonical Memory still
// matches the supplied revision and remains searchable. An obsolete
// background embedding is skipped rather than overwriting a newer vector.
func (ix *Index) HasCurrent(ctx context.Context, id domain.MemoryID, modelID string, updatedAt time.Time) (bool, error) {
	if ix == nil || ix.db == nil {
		return false, errors.New("SQLite Vector Index is closed")
	}
	if id == "" || strings.TrimSpace(modelID) == "" || updatedAt.IsZero() {
		return false, errors.New("Memory ID, model ID, and revision timestamp are required")
	}
	var exists int
	err := ix.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM memory_vectors v
		INNER JOIN memories m ON m.id=v.memory_id AND m.updated_at=v.memory_updated_at
		WHERE v.memory_id=? AND v.embedding_model=? AND v.memory_updated_at=?
			AND m.status IN (?,?)
	)`, string(id), modelID, formatTime(updatedAt), string(domain.MemoryActive), string(domain.MemoryArchived)).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check current vector for Memory %s: %w", id, err)
	}
	return exists == 1, nil
}

func (ix *Index) PutIfCurrent(ctx context.Context, memory domain.Memory, modelID string, payload []byte) (bool, error) {
	if ix == nil || ix.db == nil {
		return false, errors.New("SQLite Vector Index is closed")
	}
	if memory.ID == "" || modelID == "" || len(payload) == 0 {
		return false, errors.New("memory ID, embedding model ID, and vector payload are required")
	}
	if memory.UpdatedAt.IsZero() {
		return false, errors.New("canonical Memory UpdatedAt is required for vector indexing")
	}
	if memory.Status != domain.MemoryActive && memory.Status != domain.MemoryArchived {
		return false, nil
	}

	updatedAt := formatTime(memory.UpdatedAt)
	now := formatTime(time.Now().UTC())
	query := "INSERT INTO memory_vectors(memory_id,embedding_model,vector_payload,memory_updated_at,indexed_at) " +
		"SELECT ?,?,?,?,? WHERE EXISTS(SELECT 1 FROM memories WHERE id=? AND updated_at=? AND status IN (?,?)) " +
		"ON CONFLICT(memory_id,embedding_model) DO UPDATE SET " +
		"vector_payload=excluded.vector_payload,memory_updated_at=excluded.memory_updated_at,indexed_at=excluded.indexed_at"
	result, err := ix.db.ExecContext(ctx, query,
		string(memory.ID), modelID, payload, updatedAt, now,
		string(memory.ID), updatedAt, string(domain.MemoryActive), string(domain.MemoryArchived))
	if err != nil {
		return false, fmt.Errorf("upsert vector for memory %s: %w", memory.ID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read vector upsert result: %w", err)
	}
	return affected > 0, nil
}

func (ix *Index) DeleteMemory(ctx context.Context, id domain.MemoryID) error {
	if ix == nil || ix.db == nil {
		return errors.New("SQLite Vector Index is closed")
	}
	if id == "" {
		return errors.New("memory ID is required")
	}
	if _, err := ix.db.ExecContext(ctx, "DELETE FROM memory_vectors WHERE memory_id=?", string(id)); err != nil {
		return fmt.Errorf("delete vectors for memory %s: %w", id, err)
	}
	return nil
}

// ListVectors joins against canonical Core rows and checks revision equality,
// Scope, and lifecycle state in SQL. A stale vector is never a retrieval hit.
func (ix *Index) ListVectors(ctx context.Context, modelID string, scopes []domain.Scope, includeArchived bool) ([]ports.StoredVector, error) {
	if ix == nil || ix.db == nil {
		return nil, errors.New("SQLite Vector Index is closed")
	}
	if strings.TrimSpace(modelID) == "" {
		return nil, errors.New("embedding model ID is required")
	}
	if len(scopes) == 0 {
		return []ports.StoredVector{}, nil
	}

	scopeClauses := make([]string, 0, len(scopes))
	args := []any{modelID}
	seen := make(map[string]bool)
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return nil, fmt.Errorf("invalid vector search scope: %w", err)
		}
		key := string(scope.Type) + "\x00" + scope.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		scopeClauses = append(scopeClauses, "(m.scope_type=? AND m.scope_id=?)")
		args = append(args, string(scope.Type), scope.ID)
	}
	if len(scopeClauses) == 0 {
		return []ports.StoredVector{}, nil
	}

	statusClause := "m.status=?"
	if includeArchived {
		statusClause = "m.status IN (?,?)"
		args = append(args, string(domain.MemoryActive), string(domain.MemoryArchived))
	} else {
		args = append(args, string(domain.MemoryActive))
	}
	query := "SELECT v.memory_id,v.vector_payload,v.memory_updated_at " +
		"FROM memory_vectors v INNER JOIN memories m ON m.id=v.memory_id AND m.updated_at=v.memory_updated_at " +
		"WHERE v.embedding_model=? AND (" + strings.Join(scopeClauses, " OR ") + ") AND " + statusClause +
		" ORDER BY v.memory_id"
	rows, err := ix.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list scoped Memory vectors: %w", err)
	}
	defer rows.Close()
	out := make([]ports.StoredVector, 0)
	for rows.Next() {
		var item ports.StoredVector
		var id string
		if err := rows.Scan(&id, &item.Payload, &item.MemoryUpdatedAt); err != nil {
			return nil, fmt.Errorf("scan Memory vector: %w", err)
		}
		item.MemoryID = domain.MemoryID(id)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Memory vectors: %w", err)
	}
	return out, nil
}

func (ix *Index) ListCurrentVectorsByModel(ctx context.Context, modelID string) ([]ports.StoredVectorSnapshot, error) {
	if ix == nil || ix.db == nil {
		return nil, errors.New("SQLite Vector Index is closed")
	}
	if strings.TrimSpace(modelID) == "" {
		return nil, errors.New("embedding model ID is required")
	}
	rows, err := ix.db.QueryContext(ctx, "SELECT v.memory_id,v.vector_payload,v.memory_updated_at,m.scope_type,m.scope_id,m.status FROM memory_vectors v INNER JOIN memories m ON m.id=v.memory_id AND m.updated_at=v.memory_updated_at WHERE v.embedding_model=? AND m.status IN (?,?) ORDER BY v.memory_id", modelID, string(domain.MemoryActive), string(domain.MemoryArchived))
	if err != nil {
		return nil, fmt.Errorf("list current vectors for ANN rebuild: %w", err)
	}
	defer rows.Close()
	out := make([]ports.StoredVectorSnapshot, 0)
	for rows.Next() {
		var item ports.StoredVectorSnapshot
		var id, scopeType, scopeID, status string
		if err := rows.Scan(&id, &item.Payload, &item.MemoryUpdatedAt, &scopeType, &scopeID, &status); err != nil {
			return nil, fmt.Errorf("scan current vector snapshot: %w", err)
		}
		item.MemoryID = domain.MemoryID(id)
		item.Scope = domain.Scope{Type: domain.ScopeType(scopeType), ID: scopeID}
		item.Status = domain.MemoryStatus(status)
		if err := item.Scope.Validate(); err != nil {
			return nil, fmt.Errorf("invalid ANN snapshot Scope for %s: %w", id, err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate current ANN snapshots: %w", err)
	}
	return out, nil
}

func (ix *Index) CountCurrentVectorsByModel(ctx context.Context, modelID string) (int, error) {
	if ix == nil || ix.db == nil {
		return 0, errors.New("SQLite Vector Index is closed")
	}
	if strings.TrimSpace(modelID) == "" {
		return 0, errors.New("embedding model ID is required")
	}
	var count int
	err := ix.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_vectors v INNER JOIN memories m ON m.id=v.memory_id AND m.updated_at=v.memory_updated_at WHERE v.embedding_model=? AND m.status IN (?,?)", modelID, string(domain.MemoryActive), string(domain.MemoryArchived)).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count current vectors for model %q: %w", modelID, err)
	}
	return count, nil
}

func (ix *Index) CountVectors(ctx context.Context, modelID string, scopes []domain.Scope, includeArchived bool) (int, error) {
	if ix == nil || ix.db == nil {
		return 0, errors.New("SQLite Vector Index is closed")
	}
	if strings.TrimSpace(modelID) == "" {
		return 0, errors.New("embedding model ID is required")
	}
	if len(scopes) == 0 {
		return 0, nil
	}
	clauses := make([]string, 0, len(scopes))
	args := []any{modelID}
	seen := make(map[string]bool)
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return 0, fmt.Errorf("invalid count Scope: %w", err)
		}
		key := string(scope.Type) + "\x00" + scope.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		clauses = append(clauses, "(m.scope_type=? AND m.scope_id=?)")
		args = append(args, string(scope.Type), scope.ID)
	}
	status := "m.status=?"
	if includeArchived {
		status = "m.status IN (?,?)"
		args = append(args, string(domain.MemoryActive), string(domain.MemoryArchived))
	} else {
		args = append(args, string(domain.MemoryActive))
	}
	query := "SELECT COUNT(*) FROM memory_vectors v INNER JOIN memories m ON m.id=v.memory_id AND m.updated_at=v.memory_updated_at WHERE v.embedding_model=? AND (" + strings.Join(clauses, " OR ") + ") AND " + status
	var count int
	if err := ix.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count visible vectors: %w", err)
	}
	return count, nil
}

func formatTime(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }

// ListModels returns all embedding model namespaces present in the vector
// index (INF-008). It is read-only and used to plan model migrations.
func (ix *Index) ListModels(ctx context.Context) ([]string, error) {
	rows, err := ix.db.QueryContext(ctx, "SELECT DISTINCT embedding_model FROM memory_vectors ORDER BY embedding_model")
	if err != nil {
		return nil, fmt.Errorf("list vector models: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var model string
		if err := rows.Scan(&model); err != nil {
			return nil, err
		}
		out = append(out, model)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteModel removes all vectors for one embedding model namespace (INF-008).
// Other model namespaces are untouched, so a migration can build the new
// namespace before deleting the old one. It returns the number of rows removed.
func (ix *Index) DeleteModel(ctx context.Context, modelID string) (int64, error) {
	if strings.TrimSpace(modelID) == "" {
		return 0, errors.New("embedding model ID is required")
	}
	res, err := ix.db.ExecContext(ctx, "DELETE FROM memory_vectors WHERE embedding_model=?", modelID)
	if err != nil {
		return 0, fmt.Errorf("delete vector model %q: %w", modelID, err)
	}
	return res.RowsAffected()
}

func (ix *Index) Close() error {
	if ix == nil || ix.db == nil {
		return nil
	}
	return ix.db.Close()
}

var _ ports.VectorIndex = (*Index)(nil)
var _ ports.VectorIndexSnapshot = (*Index)(nil)
