package app

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"hippora/internal/storage"
)

// BackupService provides database backup, restore, and integrity verification
// (docs 11 §14). Backups are consistent SQLite snapshots via VACUUM INTO.
type BackupService struct {
	store storage.Store
	dbDir string
}

// NewBackupService builds a BackupService. dbDir is the directory where the
// live database lives (for locating backups and naming snapshots).
func NewBackupService(store storage.Store, dbDir string) *BackupService {
	return &BackupService{store: store, dbDir: dbDir}
}

// Backup writes a timestamped consistent snapshot into the backup directory.
func (s *BackupService) Backup(ctx context.Context, destDir string) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	name := fmt.Sprintf("hippora-%s.db", time.Now().UTC().Format("20060102T150405Z"))
	dest := filepath.Join(destDir, name)
	if err := s.store.BackupTo(ctx, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// Verify runs SQLite integrity_check on a backup file and reads its schema
// version, returning an error if the file is not a valid, intact database.
func (s *BackupService) Verify(ctx context.Context, path string) (schemaVersion int, err error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, fmt.Errorf("open backup: %w", err)
	}
	defer db.Close()

	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return 0, fmt.Errorf("integrity check: %w", err)
	}
	if integrity != "ok" {
		return 0, fmt.Errorf("integrity check failed: %s", integrity)
	}

	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&schemaVersion); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return schemaVersion, nil
}

// Restore replaces the live database with a backup file. It is intended to be
// run offline (before the server starts); it copies the backup over dest and
// verifies the result. It does NOT delete the -wal/-shm files of a running
// database, so the caller must ensure the server is stopped.
func (s *BackupService) Restore(ctx context.Context, backupPath, destPath string) error {
	// Verify the backup first.
	if _, err := s.Verify(ctx, backupPath); err != nil {
		return fmt.Errorf("verify backup before restore: %w", err)
	}

	data, err := os.ReadFile(backupPath)
	if err != nil {
		return fmt.Errorf("read backup: %w", err)
	}
	if err := os.WriteFile(destPath, data, 0o600); err != nil {
		return fmt.Errorf("write restored db: %w", err)
	}

	// Remove stale WAL/SHM files from a prior run so the restored snapshot is
	// the authoritative state (docs 11 §14).
	_ = os.Remove(destPath + "-wal")
	_ = os.Remove(destPath + "-shm")

	// Verify the restored file.
	if _, err := s.Verify(ctx, destPath); err != nil {
		return fmt.Errorf("verify restored db: %w", err)
	}
	return nil
}

// ListBackups returns *.db files in the backup directory, newest first.
func (s *BackupService) ListBackups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read backup dir: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if filepath.Ext(e.Name()) == ".db" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	// Newest first (by modification time).
	sortByModTime(out)
	return out, nil
}

func sortByModTime(paths []string) {
	// Simple insertion sort by mtime desc (small lists).
	for i := 1; i < len(paths); i++ {
		for j := i; j > 0; j-- {
			a, _ := os.Stat(paths[j-1])
			b, _ := os.Stat(paths[j])
			if b.ModTime().After(a.ModTime()) {
				paths[j-1], paths[j] = paths[j], paths[j-1]
			}
		}
	}
}
