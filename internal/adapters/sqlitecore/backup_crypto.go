package sqlitecore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// INF-011 D2: encrypted backups and retention.
//
// The encrypted container format is:
//
//	"HPB1" (4 magic bytes) | 32-byte key id (sha256 of key, hex-free raw)
//	| 12-byte GCM nonce | ciphertext (SQLite VACUUM INTO bytes, any length)
//
// The plaintext backup is never written next to the encrypted output when you
// use BackupToEncrypted (it snapshots into a temp file, encrypts, then removes
// the temp file). Key material comes from HIPPORA_BACKUP_KEY (hex or base64
// of 32 random bytes); it never gets persisted in the backup file.
const (
	encryptedBackupMagic  = "HPB1"
	encryptedBackupHeader = 4 + 32 + 12
)

// BackupKeyError means the backup key is missing or malformed.
var BackupKeyError = errors.New("invalid backup key")

// LoadBackupKeyFromEnv reads HIPPORA_BACKUP_KEY (hex or base64) and returns a
// 32-byte AES-256 key. It never logs the key material.
func LoadBackupKeyFromEnv() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("HIPPORA_BACKUP_KEY"))
	if raw == "" {
		return nil, fmt.Errorf("%w: HIPPORA_BACKUP_KEY is not set", BackupKeyError)
	}
	key, err := ParseBackupKey(raw)
	if err != nil {
		return nil, err
	}
	return key, nil
}

// ParseBackupKey accepts hex or base64 encoded 32-byte key material.
func ParseBackupKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 64 {
		if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	if b, err := decodeBase64Loose(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, fmt.Errorf("%w: expected 32 bytes as hex (64 chars) or base64", BackupKeyError)
}

func decodeBase64Loose(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("invalid base64")
}

func keyID(key []byte) [32]byte { return sha256.Sum256(key) }

// IsEncryptedBackup reports whether path starts with the HPB1 magic.
func IsEncryptedBackup(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 4)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false, err
	}
	return n == 4 && string(buf) == encryptedBackupMagic, nil
}

// EncryptBackupFile encrypts an existing plaintext SQLite backup file into
// dest (must not exist) using AES-256-GCM, then removes the plaintext file
// when removePlaintext is true (callers that used a temp file can pass true).
func EncryptBackupFile(src, dest string, key []byte, removePlaintext bool) error {
	if len(key) != 32 {
		return fmt.Errorf("%w: expected 32-byte key", BackupKeyError)
	}
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("encrypted backup destination already exists: %s", dest)
	}
	plaintext, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)
	if dir := filepath.Dir(dest); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	id := keyID(key)
	if _, err := out.Write([]byte(encryptedBackupMagic)); err != nil {
		out.Close()
		return err
	}
	if _, err := out.Write(id[:]); err != nil {
		out.Close()
		return err
	}
	if _, err := out.Write(nonce); err != nil {
		out.Close()
		return err
	}
	if _, err := out.Write(ciphertext); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if removePlaintext {
		_ = os.Remove(src)
	}
	return nil
}

// DecryptBackupFile decrypts an HPB1 container to dest (must not exist). It
// verifies the key id before decryption (wrong key yields a clear error).
func DecryptBackupFile(src, dest string, key []byte) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if len(raw) < encryptedBackupHeader || string(raw[:4]) != encryptedBackupMagic {
		return errors.New("not an encrypted HipporaMem backup (missing HPB1 magic)")
	}
	id := keyID(key)
	if string(raw[4:36]) != string(id[:]) {
		return errors.New("backup key id mismatch: wrong key")
	}
	nonce := raw[36:48]
	ciphertext := raw[48:]
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return fmt.Errorf("decrypt backup: %w", err)
	}
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("restore destination already exists: %s", dest)
	}
	if dir := filepath.Dir(dest); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(dest, plaintext, 0o600); err != nil {
		return err
	}
	return nil
}

// BackupRetention keeps the newest keep encrypted backup files matching the
// prefix in dir and removes older ones. Files with non-matching names are
// left untouched. It is deterministic by modification time then name.
func BackupRetention(dir, prefix string, keep int) (removed []string, err error) {
	if keep < 0 {
		return nil, errors.New("backup retention keep must be >= 0")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type item struct {
		name string
		mod  time.Time
	}
	var files []item
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if !strings.HasPrefix(n, prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, item{n, info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].mod.Equal(files[j].mod) {
			return files[i].name > files[j].name
		}
		return files[i].mod.After(files[j].mod)
	})
	for i := keep; i < len(files); i++ {
		if err := os.Remove(filepath.Join(dir, files[i].name)); err != nil {
			return removed, err
		}
		removed = append(removed, files[i].name)
	}
	return removed, nil
}
