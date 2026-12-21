package sqlitecore

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrationV1ToV4AddsOperationColumns(t *testing.T) {
	for _, alreadyHasColumns := range []bool{false, true} {
		name := "legacy-v1"
		if alreadyHasColumns { name = "intermediate-v1-with-columns" }
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "migration.db")
			db, err := sql.Open("sqlite", path)
			if err != nil { t.Fatal(err) }
			defer db.Close()

			if _, err := db.Exec(`CREATE TABLE core_schema_migrations (
				version INTEGER PRIMARY KEY,
				applied_at TEXT NOT NULL
			)`); err != nil { t.Fatal(err) }
			initialDDL := `CREATE TABLE memory_operations (
				id TEXT PRIMARY KEY,
				operation_type TEXT NOT NULL,
				target_memory_id TEXT NOT NULL DEFAULT '',
				idempotency_key TEXT NOT NULL UNIQUE,
				status TEXT NOT NULL CHECK(status = 'applied'),
				summary TEXT NOT NULL,
				created_at TEXT NOT NULL
			)`
			if alreadyHasColumns {
				initialDDL = `CREATE TABLE memory_operations (
					id TEXT PRIMARY KEY,
					operation_type TEXT NOT NULL,
					target_memory_id TEXT NOT NULL DEFAULT '',
					result_object_id TEXT NOT NULL DEFAULT '',
					idempotency_key TEXT NOT NULL UNIQUE,
					fingerprint TEXT NOT NULL CHECK(length(fingerprint) > 0),
					status TEXT NOT NULL CHECK(status = 'applied'),
					summary TEXT NOT NULL,
					created_at TEXT NOT NULL
				)`
			}
			if _, err := db.Exec(initialDDL); err != nil { t.Fatal(err) }
			if alreadyHasColumns {
				_, err = db.Exec(`INSERT INTO memory_operations(
					id, operation_type, target_memory_id, result_object_id, idempotency_key, fingerprint,
					status, summary, created_at
				) VALUES('old-op','memory_created','old-memory','old-result','old-key','sha256:preserved',
					'applied','old operation','2026-01-01T00:00:00Z')`)
			} else {
				_, err = db.Exec(`INSERT INTO memory_operations(
					id, operation_type, target_memory_id, idempotency_key, status, summary, created_at
				) VALUES('old-op','memory_created','old-memory','old-key','applied','old operation','2026-01-01T00:00:00Z')`)
			}
			if err != nil { t.Fatal(err) }
			if _, err := db.Exec("INSERT INTO core_schema_migrations(version,applied_at) VALUES(1,'2026-01-01T00:00:00Z')"); err != nil {
				t.Fatal(err)
			}

			if err := migrate(context.Background(), db); err != nil { t.Fatalf("migrate v1 to v2: %v", err) }
			if err := migrate(context.Background(), db); err != nil { t.Fatalf("repeat migration: %v", err) }

			for _, column := range []string{"result_object_id", "fingerprint", "plan_id", "result_status"} {
				exists, err := sqliteColumnExists(context.Background(), db, "memory_operations", column)
				if err != nil { t.Fatal(err) }
				if !exists { t.Errorf("expected column %q after migration", column) }
			}
			var version int
			if err := db.QueryRow("SELECT MAX(version) FROM core_schema_migrations").Scan(&version); err != nil { t.Fatal(err) }
			if version != 10 { t.Fatalf("schema version = %d, want 10", version) }

			var fingerprint, resultID string
			if err := db.QueryRow("SELECT fingerprint,result_object_id FROM memory_operations WHERE id='old-op'").Scan(&fingerprint,&resultID); err != nil {
				t.Fatal(err)
			}
			if alreadyHasColumns {
				if fingerprint != "sha256:preserved" || resultID != "old-result" {
					t.Fatalf("existing operation columns changed: fingerprint %q / result %q", fingerprint, resultID)
				}
			} else if fingerprint != "legacy-unavailable" || resultID != "legacy-unavailable" {
				t.Fatalf("legacy operation defaults = fingerprint %q / result %q", fingerprint, resultID)
			}
		})
	}
}

func TestMigrationV3ToV4BackfillsSourceRefs(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "source-refs.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE core_schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`CREATE TABLE memories (
		id TEXT PRIMARY KEY,
		source_ref TEXT NOT NULL DEFAULT ''
	)`); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO core_schema_migrations(version,applied_at) VALUES(3,'2026-01-01T00:00:00Z')"); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO memories(id,source_ref) VALUES('with-source','source://legacy'),('without-source','')"); err != nil { t.Fatal(err) }

	if err := migrate(ctx, db); err != nil { t.Fatalf("migrate v3 to v4: %v", err) }
	if err := migrate(ctx, db); err != nil { t.Fatalf("repeat v4 migration: %v", err) }
	for id, want := range map[string]string{
		"with-source": `["source://legacy"]`,
		"without-source": "[]",
	} {
		var got string
		if err := db.QueryRow("SELECT source_refs_json FROM memories WHERE id=?", id).Scan(&got); err != nil { t.Fatal(err) }
		if got != want { t.Errorf("memory %s source_refs_json = %q, want %q", id, got, want) }
	}
	if exists, err := sqliteColumnExists(ctx, db, "memories", "source_refs_json"); err != nil || !exists {
		t.Fatalf("source_refs_json column exists=%v err=%v", exists, err)
	}
}

func sqliteColumnExists(ctx context.Context, db *sql.DB, table, column string) (bool, error) {
	if table != "memory_operations" && table != "memories" { return false, nil }
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(" + table + ")")
	if err != nil { return false, err }
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid,&name,&columnType,&notNull,&defaultValue,&primaryKey); err != nil { return false, err }
		if name == column { return true, nil }
	}
	return false, rows.Err()
}
