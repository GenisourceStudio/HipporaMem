package upgrade

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	_ "modernc.org/sqlite"
)

func makeDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "core.db")
	s, err := sqlitecore.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSupportedSchemaVersionAndStatus(t *testing.T) {
	ctx := context.Background()
	version, err := SupportedSchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != 10 {
		t.Fatalf("supported schema version = %d, want 10", version)
	}
	db := makeDB(t)
	rep, err := Inspect(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Exists || !rep.Ready || rep.MigrationState != "current" || rep.SchemaVersion != version {
		t.Fatalf("status = %+v", rep)
	}
	if rep.Integrity != "ok" || !rep.IntegrityOK {
		t.Fatalf("integrity = %q", rep.Integrity)
	}
	missing, err := Inspect(ctx, filepath.Join(t.TempDir(), "absent.db"))
	if err != nil {
		t.Fatal(err)
	}
	if missing.Ready || missing.MigrationState != "missing" {
		t.Fatalf("missing status = %+v", missing)
	}
}

func TestCheckMigrationDoesNotTouchSource(t *testing.T) {
	ctx := context.Background()
	db := makeDB(t)
	before, err := fileHash(db)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := CheckMigration(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || !rep.SourceUnchanged || !rep.IntegrityOK {
		t.Fatalf("migration check = %+v", rep)
	}
	if rep.BeforeSchemaVersion != rep.SupportedSchemaVersion || rep.AfterSchemaVersion != rep.SupportedSchemaVersion {
		t.Fatalf("schema versions = %d -> %d (supported %d)", rep.BeforeSchemaVersion, rep.AfterSchemaVersion, rep.SupportedSchemaVersion)
	}
	after, err := fileHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("migration check modified the live database")
	}
}

func TestCheckMigrationOnBehindSchema(t *testing.T) {
	ctx := context.Background()
	db := makeDB(t)
	sqlDB, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"ALTER TABLE memories DROP COLUMN valid_from",
		"ALTER TABLE memories DROP COLUMN valid_until",
		"DELETE FROM core_schema_migrations WHERE version = 5",
		"DELETE FROM core_schema_migrations WHERE version = 6",
		"DELETE FROM core_schema_migrations WHERE version = 7",
		"DELETE FROM core_schema_migrations WHERE version = 8",
		"DELETE FROM core_schema_migrations WHERE version = 9",
		"DELETE FROM core_schema_migrations WHERE version = 10",
		"DROP TABLE review_proposal_events",
		"DROP TABLE review_proposals",
		"DROP TABLE worker_cursor",
		"DROP INDEX idx_memories_source_record",
		"ALTER TABLE memories DROP COLUMN source_record_id",
		"DROP TABLE raw_records",
	} {
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			sqlDB.Close()
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := fileHash(db)
	if err != nil {
		t.Fatal(err)
	}
	status, err := Inspect(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if status.MigrationState != "behind" || status.Ready {
		t.Fatalf("behind status = %+v", status)
	}
	rep, err := CheckMigration(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if rep.BeforeSchemaVersion != 4 || rep.AfterSchemaVersion != 10 || !rep.OK {
		t.Fatalf("behind migration check = %+v", rep)
	}
	after, err := fileHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("migration check modified the behind-schema source database")
	}
	_ = os.Remove(db)
}
