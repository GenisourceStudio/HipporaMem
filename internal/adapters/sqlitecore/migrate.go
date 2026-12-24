package sqlitecore

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaVersion = 10

var schemaMigrations = []struct {
	version int
	statements []string
}{
	{version: 1, statements: []string{
		`CREATE TABLE memories (
			id TEXT PRIMARY KEY,
			memory_type TEXT NOT NULL,
			content TEXT NOT NULL,
			scope_type TEXT NOT NULL CHECK (scope_type IN ('personal','project','agent_private')),
			scope_id TEXT NOT NULL DEFAULT '',
			importance REAL NOT NULL CHECK (importance >= 0 AND importance <= 1),
			confidence REAL NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
			status TEXT NOT NULL CHECK (status IN ('active','archived','deleted')),
			tags_json TEXT NOT NULL DEFAULT '[]',
			entities_json TEXT NOT NULL DEFAULT '[]',
			metadata_json TEXT NOT NULL DEFAULT '{}',
			source_ref TEXT NOT NULL DEFAULT '',
			access_count INTEGER NOT NULL DEFAULT 0 CHECK (access_count >= 0),
			last_accessed_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			deleted_at TEXT
		)`,
		`CREATE INDEX idx_memories_scope ON memories(scope_type, scope_id, status)`,
		`CREATE INDEX idx_memories_updated ON memories(updated_at DESC)`,
		`CREATE TABLE memory_relations (
			id TEXT PRIMARY KEY,
			source_memory_id TEXT NOT NULL REFERENCES memories(id) ON DELETE RESTRICT,
			target_memory_id TEXT NOT NULL REFERENCES memories(id) ON DELETE RESTRICT,
			relation_type TEXT NOT NULL,
			weight REAL NOT NULL CHECK (weight >= 0 AND weight <= 1),
			metadata_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL,
			CHECK (source_memory_id <> target_memory_id),
			UNIQUE(source_memory_id, target_memory_id, relation_type)
		)`,
		`CREATE INDEX idx_memory_relations_source ON memory_relations(source_memory_id, relation_type)`,
		`CREATE INDEX idx_memory_relations_target ON memory_relations(target_memory_id, relation_type)`,
		`CREATE TABLE memory_operations (
			id TEXT PRIMARY KEY,
			operation_type TEXT NOT NULL,
			target_memory_id TEXT NOT NULL DEFAULT '',
			idempotency_key TEXT NOT NULL UNIQUE,
			status TEXT NOT NULL CHECK(status = 'applied'),
			summary TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_memory_operations_target ON memory_operations(target_memory_id, created_at)`,
		`CREATE VIRTUAL TABLE memory_fts USING fts5(
			memory_id UNINDEXED,
			content,
			tags,
			entities,
			tokenize='unicode61'
		)`,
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
	}},
	{version: 2, statements: nil},
	{version: 3, statements: []string{
		`ALTER TABLE memory_operations ADD COLUMN plan_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE memory_operations ADD COLUMN result_status TEXT NOT NULL DEFAULT ''`,
	}},
	{version: 4, statements: []string{
		"ALTER TABLE memories ADD COLUMN source_refs_json TEXT NOT NULL DEFAULT '[]'",
		"UPDATE memories SET source_refs_json = CASE WHEN source_ref <> '' THEN json_array(source_ref) ELSE '[]' END",
	}},
	{version: 5, statements: []string{
		"ALTER TABLE memories ADD COLUMN valid_from TEXT",
		"ALTER TABLE memories ADD COLUMN valid_until TEXT",
	}},
	// Version 6 is applied by migrateStatusV6 (table rebuild to widen the
	// status CHECK constraint); its statements list is intentionally empty.
	{version: 6, statements: nil},
	{version: 7, statements: []string{
		`CREATE TABLE raw_records (
			id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			session_id TEXT NOT NULL,
			source_uri TEXT NOT NULL,
			record_id TEXT NOT NULL,
			ordinal INTEGER NOT NULL DEFAULT 0,
			occurred_at TEXT,
			payload TEXT NOT NULL,
			payload_format TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			source_fingerprint TEXT NOT NULL DEFAULT '',
			ingested_at TEXT NOT NULL,
			UNIQUE(agent_id, session_id, record_id)
		)`,
		`CREATE INDEX idx_raw_records_session ON raw_records(agent_id, session_id, ordinal)`,
		`ALTER TABLE memories ADD COLUMN source_record_id TEXT`,
		`CREATE INDEX idx_memories_source_record ON memories(source_record_id)`,
	}},
	{version: 8, statements: []string{
		`CREATE TABLE worker_cursor (
			name TEXT PRIMARY KEY,
			cursor_value TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
	}},
	{version: 9, statements: []string{
		`CREATE TABLE review_proposals (
			id TEXT PRIMARY KEY,
			scope_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			target_ids_json TEXT NOT NULL DEFAULT '[]',
			rationale TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			reviewer TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE review_proposal_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			proposal_id TEXT NOT NULL,
			at TEXT NOT NULL,
			from_status TEXT NOT NULL DEFAULT '',
			to_status TEXT NOT NULL,
			actor TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX idx_review_proposals_status ON review_proposals(status)`,
	}},
	// Version 10: split the coarse related_to auto edges into Mnemon-style
	// dimension types based on metadata.rule (temporal / entity / semantic).
	{version: 10, statements: []string{
		`UPDATE memory_relations SET relation_type = 'temporal'
		 WHERE relation_type = 'related_to' AND json_extract(metadata_json, '$.rule') = 'temporal_adjacency'`,
		`UPDATE memory_relations SET relation_type = 'entity'
		 WHERE relation_type = 'related_to' AND json_extract(metadata_json, '$.rule') = 'entity_cooccurrence'`,
		`UPDATE memory_relations SET relation_type = 'semantic'
		 WHERE relation_type = 'related_to' AND json_extract(metadata_json, '$.rule') = 'semantic_similarity'`,
	}},
}

func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS core_schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil { return fmt.Errorf("create core migration table: %w", err) }
	var current int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM core_schema_migrations").Scan(&current); err != nil {
		return fmt.Errorf("read core schema version: %w", err)
	}
	if current > schemaVersion {
		return fmt.Errorf("database Core schema version %d is newer than supported version %d", current, schemaVersion)
	}
	for _, migration := range schemaMigrations {
		if migration.version <= current { continue }
		if migration.version == 6 {
			if err := migrateStatusV6(ctx, db); err != nil {
				return fmt.Errorf("apply core schema migration %d: %w", migration.version, err)
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO core_schema_migrations(version, applied_at) VALUES(?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))", migration.version); err != nil {
				return fmt.Errorf("record core schema migration %d: %w", migration.version, err)
			}
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil { return fmt.Errorf("begin schema migration %d: %w", migration.version, err) }
		if migration.version == 2 {
			if err := ensureOperationColumns(ctx, tx); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("apply core schema migration %d: %w", migration.version, err)
			}
		} else if migration.version == 4 || migration.version == 5 || migration.version == 7 {
			// Some focused migration fixtures intentionally contain only the
			// Operation Ledger. Source lineage is applicable only when the
			// canonical Memory table exists.
			hasMemories, err := hasTable(ctx, tx, "memories")
			if err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("inspect Core memories for migration %d: %w", migration.version, err)
			}
			if hasMemories {
				for _, statement := range migration.statements {
					if _, err := tx.ExecContext(ctx, statement); err != nil {
						_ = tx.Rollback()
						return fmt.Errorf("apply core schema migration %d: %w", migration.version, err)
					}
				}
			}
		} else if migration.version == 10 {
			// Relation-type split is only applicable when the relations table exists
			// (focused fixtures may have only the Operation Ledger).
			hasRelations, err := hasTable(ctx, tx, "memory_relations")
			if err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("inspect Core relations for migration %d: %w", migration.version, err)
			}
			if hasRelations {
				for _, statement := range migration.statements {
					if _, err := tx.ExecContext(ctx, statement); err != nil {
						_ = tx.Rollback()
						return fmt.Errorf("apply core schema migration %d: %w", migration.version, err)
					}
				}
			}
		} else {
			for _, statement := range migration.statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("apply core schema migration %d: %w", migration.version, err)
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO core_schema_migrations(version, applied_at) VALUES(?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))", migration.version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record core schema migration %d: %w", migration.version, err)
		}
		if err := tx.Commit(); err != nil { return fmt.Errorf("commit core schema migration %d: %w", migration.version, err) }
		current = migration.version
	}
	return nil
}

func ensureOperationColumns(ctx context.Context, tx *sql.Tx) error {
	columns := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(memory_operations)")
	if err != nil { return fmt.Errorf("inspect memory_operations columns: %w", err) }
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read memory_operations columns: %w", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return fmt.Errorf("iterate memory_operations columns: %w", err) }
	if err := rows.Close(); err != nil { return fmt.Errorf("close memory_operations column rows: %w", err) }

	if !columns["result_object_id"] {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE memory_operations ADD COLUMN result_object_id TEXT NOT NULL DEFAULT 'legacy-unavailable' CHECK(length(result_object_id) > 0)"); err != nil {
			return fmt.Errorf("add operation result_object_id: %w", err)
		}
	}
	if !columns["fingerprint"] {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE memory_operations ADD COLUMN fingerprint TEXT NOT NULL DEFAULT 'legacy-unavailable' CHECK(length(fingerprint) > 0)"); err != nil {
			return fmt.Errorf("add operation fingerprint: %w", err)
		}
	}
	return nil
}
