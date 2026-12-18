package main

import (
	"context"
	"fmt"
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

func TestEncryptedBackupVerifyAndRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "core.db")
	s, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	plain := filepath.Join(dir, "backup.db")
	if err := sqlitecore.BackupTo(ctx, store, plain); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	t.Setenv("HIPPORA_BACKUP_KEY", fmt.Sprintf("%x", key))
	enc := filepath.Join(dir, "backup.db.enc")
	if err := sqlitecore.EncryptBackupFile(plain, enc, key, true); err != nil {
		t.Fatal(err)
	}
	if isEnc, _ := sqlitecore.IsEncryptedBackup(enc); !isEnc {
		t.Fatal("expected encrypted backup")
	}
	if _, err := verifyEncryptedBackup(ctx, enc); err != nil {
		t.Fatalf("verify encrypted: %v", err)
	}
	tmp := filepath.Join(dir, "dec.db")
	if err := sqlitecore.DecryptBackupFile(enc, tmp, key); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlitecore.RestoreBackup(ctx, tmp, filepath.Join(dir, "restored.db")); err != nil {
		t.Fatal(err)
	}
}
