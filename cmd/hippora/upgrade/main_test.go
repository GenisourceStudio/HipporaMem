package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/ux"
	"hippora/internal/ux/upgrade"
)

func testDB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "core.db")
	s, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestUpgradeStatusAndMigrationCheck(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	before, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ok, err := run(ctx, []string{"status", "-db", db}, &out)
	if err != nil || !ok {
		t.Fatalf("status: ok=%v err=%v", ok, err)
	}
	var status upgrade.StatusReport
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Ready || status.MigrationState != "current" {
		t.Fatalf("status = %+v", status)
	}
	out.Reset()
	ok, err = run(ctx, []string{"check-migration", "-db", db}, &out)
	if err != nil || !ok {
		t.Fatalf("check-migration: ok=%v err=%v", ok, err)
	}
	var migration upgrade.MigrationReport
	if err := json.Unmarshal(out.Bytes(), &migration); err != nil {
		t.Fatal(err)
	}
	if !migration.OK || !migration.SourceUnchanged {
		t.Fatalf("migration report = %+v", migration)
	}
	after, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("upgrade CLI mutated the live database")
	}
}

func TestUpgradeUsageAndMissingDB(t *testing.T) {
	ctx := context.Background()
	for _, args := range [][]string{
		{},
		{"unknown"},
		{"status"},
	} {
		if _, err := run(ctx, args, &bytes.Buffer{}); !ux.IsUsage(err) {
			t.Errorf("args %v: want usage error, got %v", args, err)
		}
	}
	ok, err := run(ctx, []string{"status", "-db", filepath.Join(t.TempDir(), "absent.db")}, &bytes.Buffer{})
	if err != nil || ok {
		t.Fatalf("missing database: ok=%v err=%v", ok, err)
	}
}
