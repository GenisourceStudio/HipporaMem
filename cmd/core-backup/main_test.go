package main

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
)

func TestBackupVerifyRestoreViaSQLitecore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "core.db")
	s, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	store, _ := sqlitecore.Open(ctx, dbPath)
	defer store.Close()
	dest := filepath.Join(dir, "backup.db")
	if err := sqlitecore.BackupTo(ctx, store, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlitecore.VerifyBackup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlitecore.RestoreBackup(ctx, dest, filepath.Join(dir, "restored.db")); err != nil {
		t.Fatal(err)
	}
}
