package sqlitecore

import (
	"context"
	"database/sql"
	"fmt"
)

// migrateStatusV6 rebuilds the memories table to widen the status CHECK
// constraint with the lifecycle statuses added by the Background Worker design
// (candidate, pending_review, superseded, expired).
//
// SQLite cannot ALTER a CHECK constraint, so this is the documented
// "table rebuild" procedure: create new table, copy rows, drop old table,
// rename new, recreate indexes and FTS triggers. Foreign keys from
// memory_relations / memory_vectors point at memories, so the rebuild runs on
// a dedicated connection with PRAGMA foreign_keys=OFF (connection-local and a
// no-op inside a transaction; must be set outside), then PRAGMA
// foreign_key_check verifies integrity before re-enabling.
func migrateStatusV6(ctx context.Context, db *sql.DB) error {
	if ok, err := hasMemoriesColumns(ctx, db); err != nil {
		return err
	} else if !ok {
		// Focused fixtures may contain only the Operation Ledger; nothing to do.
		return nil
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for status migration: %w", err)
	}
	defer conn.Close()
	// PRAGMA foreign_keys is connection-local and cannot be changed inside a
	// transaction. Save/restore the previous value to be polite.
	var prev int
	_ = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&prev)
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return fmt.Errorf("disable foreign keys for status migration: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA foreign_keys=%d", prev)) }()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	fail := func(e error) error { _ = tx.Rollback(); return e }

	const newDDL = `CREATE TABLE memories_new_v6 (
			id TEXT PRIMARY KEY,
			memory_type TEXT NOT NULL,
			content TEXT NOT NULL,
			scope_type TEXT NOT NULL CHECK (scope_type IN ('personal','project','agent_private')),
			scope_id TEXT NOT NULL DEFAULT '',
			importance REAL NOT NULL CHECK (importance >= 0 AND importance <= 1),
			confidence REAL NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
			status TEXT NOT NULL CHECK (status IN ('candidate','pending_review','active','superseded','archived','expired','deleted')),
			tags_json TEXT NOT NULL DEFAULT '[]',
			entities_json TEXT NOT NULL DEFAULT '[]',
			metadata_json TEXT NOT NULL DEFAULT '{}',
			source_ref TEXT NOT NULL DEFAULT '',
			access_count INTEGER NOT NULL DEFAULT 0 CHECK (access_count >= 0),
			last_accessed_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			deleted_at TEXT,
			source_refs_json TEXT NOT NULL DEFAULT '[]',
			valid_from TEXT,
			valid_until TEXT
		)`
	if _, err := tx.ExecContext(ctx, newDDL); err != nil {
		return fail(fmt.Errorf("create memories_new_v6: %w", err))
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memories_new_v6 (
		id, memory_type, content, scope_type, scope_id, importance, confidence, status,
		tags_json, entities_json, metadata_json, source_ref, access_count, last_accessed_at,
		created_at, updated_at, deleted_at, source_refs_json, valid_from, valid_until)
		SELECT id, memory_type, content, scope_type, scope_id, importance, confidence, status,
		tags_json, entities_json, metadata_json, source_ref, access_count, last_accessed_at,
		created_at, updated_at, deleted_at, source_refs_json, valid_from, valid_until FROM memories`); err != nil {
		return fail(fmt.Errorf("copy memories into memories_new_v6: %w", err))
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE memories`); err != nil {
		return fail(fmt.Errorf("drop old memories: %w", err))
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE memories_new_v6 RENAME TO memories`); err != nil {
		return fail(fmt.Errorf("rename memories_new_v6: %w", err))
	}
	// Recreate indexes and FTS triggers dropped with the old table.
	recreate := []string{
		`CREATE INDEX idx_memories_scope ON memories(scope_type, scope_id, status)`,
		`CREATE INDEX idx_memories_updated ON memories(updated_at DESC)`,
		`CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories
		WHEN new.status <> 'deleted'
		BEGIN
			INSERT INTO memory_fts(memory_id, content, tags, entities)
			VALUES(new.id, new.content, new.tags_json, new.entities_json);
		END`,
		`CREATE TRIGGER memories_fts_update AFTER UPDATE ON memories
		BEGIN
			DELETE FROM memory_fts WHERE memory_id = old.id;
			INSERT INTO memory_fts(memory_id, content, tags, entities)
			SELECT new.id, new.content, new.tags_json, new.entities_json
			WHERE new.status <> 'deleted';
		END`,
		`CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories
		BEGIN
			DELETE FROM memory_fts WHERE memory_id = old.id;
		END`,
	}
	for i, stmt := range recreate {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fail(fmt.Errorf("recreate memories object %d: %w", i, err))
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit status migration: %w", err)
	}
	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check after status migration: %w", err)
	}
	var violations int
	for rows.Next() {
		violations++
	}
	rows.Close()
	if violations > 0 {
		return fmt.Errorf("status migration left %d foreign key violations", violations)
	}
	return nil
}

// hasMemoriesColumns reports whether the memories table exists in its full
// (v5) shape. Focused migration fixtures may have only memory_operations, or
// a minimal memories stub — those are skipped.
func hasMemoriesColumns(ctx context.Context, db *sql.DB) (bool, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(memories)")
	if err != nil { return false, err }
	defer rows.Close()
	cols := 0
	for rows.Next() { cols++ }
	if err := rows.Err(); err != nil { return false, err }
	if cols == 0 { return false, nil }
	// Require the v5 column set we rebuild from (see migrate.go).
	var n int
	for _, col := range []string{"status", "updated_at", "source_refs_json", "valid_from", "valid_until", "metadata_json", "access_count"} {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('memories') WHERE name = ?", col).Scan(&n); err != nil { return false, err }
		if n == 0 { return false, nil }
	}
	return true, nil
}
