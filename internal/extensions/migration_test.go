package extensions

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func openMigrationDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "ext.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestExtensionMigrationsUseIsolatedLedgerAndAreIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openMigrationDB(t)
	set := MigrationSet{ExtensionID: "evidence", Migrations: []Migration{
		{Version: 1, Statements: []string{"CREATE TABLE ext_evidence (id TEXT PRIMARY KEY, value TEXT)"}},
		{Version: 2, Statements: []string{"ALTER TABLE ext_evidence ADD COLUMN note TEXT"}},
	}}
	n, err := RunMigrations(ctx, db, set)
	if err != nil || n != 2 {
		t.Fatalf("first run n=%d err=%v", n, err)
	}
	n, err = RunMigrations(ctx, db, set)
	if err != nil || n != 0 {
		t.Fatalf("replay n=%d err=%v", n, err)
	}
	v, err := ExtensionVersion(ctx, db, "evidence")
	if err != nil || v != 2 {
		t.Fatalf("version=%d err=%v", v, err)
	}
	// ledger is extension-specific; another extension has none
	v2, err := ExtensionVersion(ctx, db, "notes")
	if err != nil || v2 != 0 {
		t.Fatalf("other extension version=%d err=%v", v2, err)
	}
	var rows int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='extension_migrations_notes'").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatal("migrating one extension must not create another's ledger")
	}
}

func TestDisabledExtensionDoesNotMigrateOrBlockCore(t *testing.T) {
	ctx := context.Background()
	db := openMigrationDB(t)
	// Simulate Core: a core-owned table independent of extension migrations.
	if _, err := db.Exec("CREATE TABLE memories (id TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO memories(id) VALUES('core-1')"); err != nil {
		t.Fatal(err)
	}

	registry, err := Register(contract("evidence", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Disable("evidence"); err != nil {
		t.Fatal(err)
	}
	// The caller only runs migrations for enabled extensions.
	for _, id := range registry.Enabled() {
		if id == "evidence" {
			t.Fatal("disabled extension still enabled")
		}
	}
	v, _ := ExtensionVersion(ctx, db, "evidence")
	if v != 0 {
		t.Fatalf("disabled extension version = %d", v)
	}
	var coreRows int
	if err := db.QueryRow("SELECT COUNT(*) FROM memories").Scan(&coreRows); err != nil {
		t.Fatal(err)
	}
	if coreRows != 1 {
		t.Fatalf("core rows = %d", coreRows)
	}
}

func TestMigrationValidation(t *testing.T) {
	if _, err := RunMigrations(context.Background(), nil, MigrationSet{ExtensionID: "x"}); err == nil {
		t.Fatal("nil db must fail")
	}
	set := MigrationSet{ExtensionID: "x", Migrations: []Migration{{Version: 0, Statements: []string{"SELECT 1"}}}}
	if _, err := RunMigrations(context.Background(), openMigrationDB(t), set); err == nil {
		t.Fatal("invalid version must fail")
	}
	set = MigrationSet{ExtensionID: "x", Migrations: []Migration{{Version: 1, Statements: []string{"CREATE TABLE t (id TEXT)"}}, {Version: 1, Statements: []string{"SELECT 1"}}}}
	if _, err := RunMigrations(context.Background(), openMigrationDB(t), set); err == nil {
		t.Fatal("duplicate version must fail")
	}
}
