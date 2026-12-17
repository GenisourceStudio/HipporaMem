package sqlitecore

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// BackupInfo summarizes a Core SQLite backup file.
type BackupInfo struct {
	Path          string `json:"path"`
	SizeBytes     int64  `json:"size_bytes"`
	SchemaVersion int    `json:"schema_version"`
	Memories      int    `json:"memories"`
	MemoryFTS     int    `json:"memory_fts"`
	MemoryVectors int    `json:"memory_vectors"`
	MemoryOps     int    `json:"memory_operations"`
	Integrity     string `json:"integrity"`
}

// BackupTo writes a consistent snapshot of the live Core database to dest
// using SQLite VACUUM INTO (safe under WAL mode). It refuses to overwrite an
// existing destination file.
func BackupTo(ctx context.Context, store *Store, dest string) error {
	if store == nil {
		return fmt.Errorf("core store is required")
	}
	if dest == "" {
		return fmt.Errorf("backup destination is required")
	}
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("backup destination already exists: %s", dest)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat backup destination: %w", err)
	}
	if dir := filepath.Dir(dest); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create backup directory: %w", err)
		}
	}
	if _, err := store.db.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return fmt.Errorf("vacuum into backup: %w", err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return fmt.Errorf("restrict backup permissions: %w", err)
	}
	return nil
}

// VerifyBackup opens a backup file read-only and reports its integrity and
// row counts. It fails when SQLite's integrity_check is not ok or the file
// is not a Core database (no core_schema_migrations).
func VerifyBackup(ctx context.Context, path string) (BackupInfo, error) {
	info := BackupInfo{Path: path}
	st, err := os.Stat(path)
	if err != nil {
		return info, err
	}
	info.SizeBytes = st.Size()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return info, err
	}
	defer db.Close()
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&info.Integrity); err != nil {
		return info, err
	}
	if info.Integrity != "ok" {
		return info, fmt.Errorf("backup integrity_check failed: %s", info.Integrity)
	}
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM core_schema_migrations").Scan(&info.SchemaVersion); err != nil {
		return info, fmt.Errorf("backup has no core_schema_migrations: %w", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memories").Scan(&info.Memories); err != nil {
		return info, err
	}
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_fts").Scan(&info.MemoryFTS)
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_operations").Scan(&info.MemoryOps)
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_vectors").Scan(&info.MemoryVectors)
	return info, nil
}

// RestoreBackup replaces destPath with the backup file (offline operation;
// callers must stop the server first). It verifies the backup first, copies
// it to destPath with mode 0600, removes stale -wal/-shm files, then
// verifies the restored database.
func RestoreBackup(ctx context.Context, backupPath, destPath string) (BackupInfo, error) {
	info, err := VerifyBackup(ctx, backupPath)
	if err != nil {
		return info, fmt.Errorf("verify backup before restore: %w", err)
	}
	data, err := os.ReadFile(backupPath)
	if err != nil {
		return info, err
	}
	if dir := filepath.Dir(destPath); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return info, err
		}
	}
	if err := os.WriteFile(destPath, data, 0o600); err != nil {
		return info, err
	}
	_ = os.Remove(destPath + "-wal")
	_ = os.Remove(destPath + "-shm")
	restored, err := VerifyBackup(ctx, destPath)
	if err != nil {
		return info, fmt.Errorf("verify restored database: %w", err)
	}
	return restored, nil
}
