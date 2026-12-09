package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/domain"
)

func TestBackupVerifyRestore(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// Seed a memory.
	seedMemory(t, store, domain.ID("m1"), "a", "p", "semantic", "project_fact", "备份测试记忆")
	if err := store.Memories().UpdateStatus(ctx, domain.ID("m1"), domain.StatusActive); err != nil {
		t.Fatalf("set status: %v", err)
	}

	dir := t.TempDir()
	svc := NewBackupService(store)

	// Backup.
	backupPath, err := svc.Backup(ctx, dir)
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}

	// Verify the backup.
	ver, err := svc.Verify(ctx, backupPath)
	if err != nil {
		t.Fatalf("verify backup: %v", err)
	}
	if ver < 3 {
		t.Errorf("schema version = %d, want >= 3", ver)
	}

	// List backups.
	paths, err := svc.ListBackups(dir)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(paths) != 1 {
		t.Errorf("list = %d backups, want 1", len(paths))
	}

	// Restore into a fresh path (simulating offline restore).
	restoredPath := filepath.Join(dir, "fresh", "data", "restored.db")
	if err := svc.Restore(ctx, backupPath, restoredPath); err != nil {
		t.Fatalf("restore: %v", err)
	}

	// The restored file should be a valid DB with the seeded memory.
	restoredVer, err := svc.Verify(ctx, restoredPath)
	if err != nil {
		t.Fatalf("verify restored: %v", err)
	}
	if restoredVer != ver {
		t.Errorf("restored schema version = %d, want %d", restoredVer, ver)
	}
}

func TestVerifyRejectsInvalid(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	dir := t.TempDir()
	svc := NewBackupService(store)

	bad := filepath.Join(dir, "bad.db")
	if err := os.WriteFile(bad, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Verify(ctx, bad); err == nil {
		t.Error("expected Verify to reject a non-database file")
	}
}
