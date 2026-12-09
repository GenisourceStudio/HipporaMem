package sqlite

import (
	"context"
	"fmt"
)

// schemaVersion is the current migration version.
const schemaVersion = 8

// migrations is the ordered list of schema migrations. Each entry upgrades the
// schema by one version. Migrations must be append-only and repeatable
// (docs 06 §10).
var migrations = []struct {
	version int
	stmts   []string
}{
	{
		version: 1,
		stmts: []string{
			// Canonical data tables (docs 06 §4). Round 1 covers the P0 subset:
			// memories, memory_versions, sources, events, jobs.
			`CREATE TABLE IF NOT EXISTS memories (
				id                 TEXT PRIMARY KEY,
				scope_type         TEXT NOT NULL DEFAULT 'personal',
				agent_id           TEXT NOT NULL DEFAULT '',
				project_id         TEXT NOT NULL DEFAULT '',
				cognitive_type     TEXT NOT NULL DEFAULT '',
				content_category   TEXT NOT NULL DEFAULT '',
				content            TEXT NOT NULL,
				normalized_content TEXT NOT NULL DEFAULT '',
				confidence         REAL NOT NULL DEFAULT 0,
				importance         REAL NOT NULL DEFAULT 0,
				status             TEXT NOT NULL DEFAULT 'candidate',
				valid_from         TEXT,
				valid_until        TEXT,
				created_at         TEXT NOT NULL,
				updated_at         TEXT NOT NULL,
				last_accessed_at   TEXT,
				access_count       INTEGER NOT NULL DEFAULT 0,
				current_version    INTEGER NOT NULL DEFAULT 0,
				metadata_json      TEXT
			)`,

			`CREATE TABLE IF NOT EXISTS memory_versions (
				id               TEXT PRIMARY KEY,
				memory_id        TEXT NOT NULL,
				version_no       INTEGER NOT NULL,
				content          TEXT NOT NULL,
				cognitive_type   TEXT NOT NULL DEFAULT '',
				content_category TEXT NOT NULL DEFAULT '',
				confidence       REAL NOT NULL DEFAULT 0,
				importance       REAL NOT NULL DEFAULT 0,
				status           TEXT NOT NULL DEFAULT 'candidate',
				change_type      TEXT NOT NULL DEFAULT '',
				change_reason    TEXT NOT NULL DEFAULT '',
				source_id        TEXT NOT NULL DEFAULT '',
				created_at       TEXT NOT NULL,
				created_by       TEXT NOT NULL DEFAULT '',
				UNIQUE (memory_id, version_no)
			)`,

			`CREATE TABLE IF NOT EXISTS sources (
				id                   TEXT PRIMARY KEY,
				source_type          TEXT NOT NULL DEFAULT '',
				source_ref           TEXT NOT NULL DEFAULT '',
				source_event_id      TEXT NOT NULL DEFAULT '',
				actor                TEXT NOT NULL DEFAULT '',
				event_at             TEXT,
				evidence_pointer     TEXT NOT NULL DEFAULT '',
				trust_level          REAL NOT NULL DEFAULT 0,
				raw_content_retained INTEGER NOT NULL DEFAULT 0,
				metadata_json        TEXT,
				created_at           TEXT NOT NULL
			)`,

			`CREATE TABLE IF NOT EXISTS events (
				id                TEXT PRIMARY KEY,
				scope_type        TEXT NOT NULL DEFAULT 'personal',
				agent_id          TEXT NOT NULL DEFAULT '',
				project_id        TEXT NOT NULL DEFAULT '',
				event_type        TEXT NOT NULL DEFAULT '',
				source_ref        TEXT NOT NULL DEFAULT '',
				idempotency_key   TEXT NOT NULL DEFAULT '',
				payload_hash      TEXT NOT NULL DEFAULT '',
				occurred_at       TEXT NOT NULL,
				received_at       TEXT NOT NULL,
				processing_status TEXT NOT NULL DEFAULT '',
				metadata_json     TEXT
			)`,

			`CREATE TABLE IF NOT EXISTS jobs (
				id               TEXT PRIMARY KEY,
				job_type         TEXT NOT NULL DEFAULT '',
				idempotency_key  TEXT NOT NULL DEFAULT '',
				status           TEXT NOT NULL DEFAULT 'pending',
				payload_json     TEXT,
				attempt_count    INTEGER NOT NULL DEFAULT 0,
				max_attempts     INTEGER NOT NULL DEFAULT 3,
				available_at     TEXT NOT NULL,
				locked_at        TEXT,
				last_error       TEXT NOT NULL DEFAULT '',
				created_at       TEXT NOT NULL,
				updated_at       TEXT NOT NULL
			)`,

			// Base indexes (docs 06 §6.1). Kept to the P0 query patterns.
			`CREATE INDEX IF NOT EXISTS idx_memories_scope_project ON memories (scope_type, project_id, status)`,
			`CREATE INDEX IF NOT EXISTS idx_memories_scope_agent ON memories (scope_type, agent_id, status)`,
			`CREATE INDEX IF NOT EXISTS idx_memories_type_category ON memories (cognitive_type, content_category)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_versions_memory ON memory_versions (memory_id, version_no)`,
			`CREATE INDEX IF NOT EXISTS idx_events_idempotency ON events (idempotency_key)`,
			`CREATE INDEX IF NOT EXISTS idx_jobs_status_available ON jobs (status, available_at)`,

			// Full-text index over memory content. The trigram tokenizer is used
			// because it segments CJK text far better than the default
			// unicode61 tokenizer (Stage 0 finding; see docs 06 §6.2).
			`CREATE VIRTUAL TABLE IF NOT EXISTS memories_fts USING fts5(
				memory_id UNINDEXED,
				content,
				tokenize='trigram'
			)`,
		},
	},
	{
		version: 2,
		stmts: []string{
			// worker_id tracks which worker holds a job's lease (observability
			// + lease recovery, docs 06 §4.10, docs 15 Task 0.8).
			`ALTER TABLE jobs ADD COLUMN worker_id TEXT NOT NULL DEFAULT ''`,
			`CREATE INDEX IF NOT EXISTS idx_jobs_lease ON jobs (status, locked_at)`,
		},
	},
	{
		version: 3,
		stmts: []string{
			// Entities + relations + memory-entity links (docs 06 §4.6-4.8).
			`CREATE TABLE IF NOT EXISTS entities (
				id              TEXT PRIMARY KEY,
				entity_type     TEXT NOT NULL DEFAULT '',
				canonical_name  TEXT NOT NULL,
				normalized_name TEXT NOT NULL DEFAULT '',
				aliases_json    TEXT,
				description     TEXT NOT NULL DEFAULT '',
				metadata_json   TEXT,
				created_at      TEXT NOT NULL,
				updated_at      TEXT NOT NULL
			)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_entities_norm ON entities (normalized_name)`,

			`CREATE TABLE IF NOT EXISTS relations (
				id               TEXT PRIMARY KEY,
				from_object_id   TEXT NOT NULL,
				from_object_type TEXT NOT NULL DEFAULT '',
				to_object_id     TEXT NOT NULL,
				to_object_type   TEXT NOT NULL DEFAULT '',
				relation_type    TEXT NOT NULL DEFAULT '',
				confidence       REAL NOT NULL DEFAULT 0,
				source_id        TEXT NOT NULL DEFAULT '',
				metadata_json    TEXT,
				created_at       TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_relations_from ON relations (from_object_id, relation_type)`,
			`CREATE INDEX IF NOT EXISTS idx_relations_to ON relations (to_object_id, relation_type)`,

			`CREATE TABLE IF NOT EXISTS memory_entities (
				memory_id  TEXT NOT NULL,
				entity_id  TEXT NOT NULL,
				role       TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				PRIMARY KEY (memory_id, entity_id)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_entities_entity ON memory_entities (entity_id)`,
		},
	},
	{
		version: 4,
		stmts: []string{
			// Summary index: high-density facts distilled from raw turns.
			// Searching summaries avoids the semantic dilution of averaging 20+
			// filler turns into one vector (docs 18 §10; LoCoMo segment experiment).
			`CREATE TABLE IF NOT EXISTS summaries (
				id            TEXT PRIMARY KEY,
				agent_id      TEXT NOT NULL DEFAULT '',
				project_id    TEXT NOT NULL DEFAULT '',
				content       TEXT NOT NULL,
				dia_ids_json  TEXT NOT NULL DEFAULT '[]',
				metadata_json TEXT,
				created_at    TEXT NOT NULL,
				updated_at    TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_summaries_scope ON summaries (agent_id, project_id)`,
			`CREATE VIRTUAL TABLE IF NOT EXISTS summaries_fts USING fts5(
				summary_id UNINDEXED,
				content,
				tokenize='trigram'
			)`,
		},
	},
	{
		version: 5,
		stmts: []string{
			// Pending summary state: turns accumulated per scope until the
			// SoMem-style dual threshold (tokens or idle) fires.
			`CREATE TABLE IF NOT EXISTS summary_pending (
				agent_id       TEXT NOT NULL,
				project_id     TEXT NOT NULL,
				turns_json     TEXT NOT NULL DEFAULT '[]',
				tokens         INTEGER NOT NULL DEFAULT 0,
				last_message_at TEXT NOT NULL,
				PRIMARY KEY (agent_id, project_id)
			)`,
		},
	},

	{
		version: 6,
		stmts: []string{
			// Persistent vector payloads are shared by the HTTP service and
			// independently launched MCP processes using the same SQLite file.
			`CREATE TABLE IF NOT EXISTS memory_vectors (
				memory_id       TEXT NOT NULL,
				embedding_model TEXT NOT NULL,
				vector_json     BLOB NOT NULL,
				updated_at      TEXT NOT NULL,
				PRIMARY KEY (memory_id, embedding_model)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_memory_vectors_model ON memory_vectors (embedding_model, memory_id)`,
		},
	},

	{
		version: 7,
		stmts: []string{
			// Scope the idempotency registry to the current single-user model.
			// Tenant, owner, and workspace dimensions are intentionally absent.
			`CREATE TABLE IF NOT EXISTS event_idempotency_keys (
				scope_type      TEXT NOT NULL,
				agent_id        TEXT NOT NULL,
				project_id      TEXT NOT NULL,
				event_type      TEXT NOT NULL,
				idempotency_key TEXT NOT NULL,
				event_id        TEXT NOT NULL,
				PRIMARY KEY (scope_type, agent_id, project_id, event_type, idempotency_key)
			)`,
			// Retain all events; for historical duplicate keys, keep the
			// earliest received event as the canonical retry target.
			`INSERT OR IGNORE INTO event_idempotency_keys (
				scope_type, agent_id, project_id, event_type, idempotency_key, event_id
			)
			SELECT scope_type, agent_id, project_id, event_type, idempotency_key, id
			FROM events
			WHERE idempotency_key <> ''
			ORDER BY received_at ASC, id ASC`,
			`CREATE INDEX IF NOT EXISTS idx_event_idempotency_event
				ON event_idempotency_keys (event_id)`,
		},
	},
	{
		version: 8,
		stmts: []string{
			// Record the canonical memory version represented by each vector.
			// Existing rows default to 0 and are refreshed by Rebuild once.
			`ALTER TABLE memory_vectors ADD COLUMN memory_version INTEGER NOT NULL DEFAULT 0`,
		},
	},
}

// migrate applies any pending migrations and records the schema version.
func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var current int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration tx: %w", err)
		}
		for _, stmt := range m.stmts {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("migrate to v%d: %w", m.version, err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			m.version, nowISO()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration v%d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration v%d: %w", m.version, err)
		}
	}
	return s.validateLocalSchema(ctx)
}

func (s *Store) validateLocalSchema(ctx context.Context) error {
	for _, table := range []string{"memories", "events"} {
		rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
		if err != nil {
			return fmt.Errorf("inspect %s schema: %w", table, err)
		}
		hasScopeType := false
		for rows.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue any
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				rows.Close()
				return fmt.Errorf("read %s schema: %w", table, err)
			}
			if name == "scope_type" {
				hasScopeType = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("read %s schema rows: %w", table, err)
		}
		rows.Close()
		if !hasScopeType {
			return fmt.Errorf("incompatible SQLite database schema: %s.scope_type is missing; this release requires a fresh database and does not migrate older prototype data", table)
		}
	}
	return nil
}
