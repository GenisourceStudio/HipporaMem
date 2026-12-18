package sqlitecore

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func makeBackup(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := BackupTo(ctx, store, dest); err != nil {
		t.Fatal(err)
	}
	return dest
}

func TestEncryptedBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := makeBackup(t)
	key := newTestKey(t)
	enc := filepath.Join(t.TempDir(), "backup.db.enc")
	if err := EncryptBackupFile(src, enc, key, false); err != nil {
		t.Fatal(err)
	}
	isEnc, err := IsEncryptedBackup(enc)
	if err != nil || !isEnc {
		t.Fatalf("IsEncryptedBackup=%v err=%v", isEnc, err)
	}
	plain := filepath.Join(t.TempDir(), "restored.db")
	if err := DecryptBackupFile(enc, plain, key); err != nil {
		t.Fatal(err)
	}
	info, err := VerifyBackup(ctx, plain)
	if err != nil || info.Integrity != "ok" {
		t.Fatalf("restored backup verify: %+v err=%v", info, err)
	}
}

func TestEncryptedBackupWrongKeyAndTamper(t *testing.T) {
	src := makeBackup(t)
	key := newTestKey(t)
	enc := filepath.Join(t.TempDir(), "b.enc")
	if err := EncryptBackupFile(src, enc, key, false); err != nil {
		t.Fatal(err)
	}
	other := newTestKey(t)
	if err := DecryptBackupFile(enc, filepath.Join(t.TempDir(), "x.db"), other); err == nil {
		t.Fatal("wrong key must fail")
	}
	raw, _ := os.ReadFile(enc)
	raw[len(raw)-1] ^= 0xff
	os.WriteFile(enc, raw, 0o600)
	if err := DecryptBackupFile(enc, filepath.Join(t.TempDir(), "x.db"), key); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
}

func TestParseBackupKeyAndEnv(t *testing.T) {
	key := newTestKey(t)
	if got, err := ParseBackupKey(hexEncode(key)); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("hex parse: %v", err)
	}
	if _, err := ParseBackupKey("short"); err == nil {
		t.Fatal("bad key must fail")
	}
	os.Setenv("HIPPORA_BACKUP_KEY", hexEncode(key))
	defer os.Unsetenv("HIPPORA_BACKUP_KEY")
	if got, err := LoadBackupKeyFromEnv(); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("env key: %v", err)
	}
}

func TestBackupRetentionKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	prefix := "core-backup-"
	var names []string
	for i := 0; i < 5; i++ {
		n := prefix + string(rune('a'+i)) + ".enc"
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o600)
		mod := time.Now().Add(time.Duration(i) * time.Minute)
		os.Chtimes(p, mod, mod)
		names = append(names, n)
	}
	os.WriteFile(filepath.Join(dir, "keep-me.txt"), []byte("y"), 0o600)
	removed, err := BackupRetention(dir, prefix, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 3 {
		t.Fatalf("removed %v", removed)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Fatalf("remaining entries %d", len(entries))
	}
}

func hexEncode(b []byte) string {
	out := make([]byte, len(b)*2)
	const hexchars = "0123456789abcdef"
	for i, v := range b {
		out[i*2] = hexchars[v>>4]
		out[i*2+1] = hexchars[v&0xf]
	}
	return string(out)
}
