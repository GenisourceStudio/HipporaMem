package sqlitecore

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/core/domain"
)

func TestBackupVerifyRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openIntegrityStore(t)
	if err := s.CreateMemory(ctx, domain.Memory{ID: "bk-1", Type: "fact", Content: "backup roundtrip content", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: domain.MemoryActive}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.db")
	if err := BackupTo(ctx, s, dest); err != nil {
		t.Fatal(err)
	}
	info, err := VerifyBackup(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Integrity != "ok" || info.Memories != 1 || info.SchemaVersion == 0 {
		t.Fatalf("info = %+v", info)
	}
	if err := BackupTo(ctx, s, dest); err == nil {
		t.Fatal("backup to existing destination must fail")
	}

	restoredPath := filepath.Join(dir, "restored.db")
	restored, err := RestoreBackup(ctx, dest, restoredPath)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Memories != 1 {
		t.Fatalf("restored = %+v", restored)
	}
	// restored database opens and reads
	rs, err := OpenReadOnly(ctx, restoredPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	m, err := rs.GetMemory(ctx, "bk-1")
	if err != nil || m.Content != "backup roundtrip content" {
		t.Fatalf("restored memory = %+v err=%v", m, err)
	}
}

func TestVerifyBackupRejectsNonCoreFile(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.db")
	if err := writeFile(bad, "not a database"); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBackup(context.Background(), bad); err == nil {
		t.Fatal("non-Core file must fail verification")
	}
}

func writeFile(path, content string) error { return os.WriteFile(path, []byte(content), 0o600) }
