// Package upgrade reports installation/upgrade status and validates migration
// readiness on a disposable copy of a Core database (UX-005). It never runs a
// migration against the live database.
package upgrade

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"hippora/internal/adapters/sqlitecore"
)

// StatusReport is the version/schema/prerequisite status of one Core database.
type StatusReport struct {
	DBPath                 string         `json:"db_path"`
	Exists                 bool           `json:"exists"`
	SchemaVersion          int            `json:"schema_version"`
	SupportedSchemaVersion int            `json:"supported_schema_version"`
	MigrationState         string         `json:"migration_state"` // missing | behind | current | ahead
	Integrity              string         `json:"integrity"`
	IntegrityOK            bool           `json:"integrity_ok"`
	Counts                 map[string]int `json:"counts,omitempty"`
	Ready                  bool           `json:"ready"`
	Issues                 []string       `json:"issues,omitempty"`
}

// MigrationReport is the result of applying migrations to a snapshot copy.
type MigrationReport struct {
	SourceDB               string   `json:"source_db"`
	SourceUnchanged        bool     `json:"source_unchanged"`
	BeforeSchemaVersion    int      `json:"before_schema_version"`
	AfterSchemaVersion     int      `json:"after_schema_version"`
	SupportedSchemaVersion int      `json:"supported_schema_version"`
	BeforeIntegrity        string   `json:"before_integrity"`
	AfterIntegrity         string   `json:"after_integrity"`
	IntegrityOK            bool     `json:"integrity_ok"`
	OK                     bool     `json:"ok"`
	Notes                  []string `json:"notes,omitempty"`
}

// SupportedSchemaVersion derives the current schema version from a freshly
// migrated throwaway database, avoiding a duplicated version constant.
func SupportedSchemaVersion(ctx context.Context) (int, error) {
	dir, err := os.MkdirTemp("", "hippora-schema-probe-")
	if err != nil {
		return 0, fmt.Errorf("create schema probe directory: %w", err)
	}
	defer os.RemoveAll(dir)
	probePath := filepath.Join(dir, "probe.db")
	s, err := sqlitecore.Open(ctx, probePath)
	if err != nil {
		return 0, fmt.Errorf("open schema probe: %w", err)
	}
	if err := s.Close(); err != nil {
		return 0, err
	}
	info, err := sqlitecore.VerifyBackup(ctx, probePath)
	if err != nil {
		return 0, fmt.Errorf("verify schema probe: %w", err)
	}
	return info.SchemaVersion, nil
}

// Inspect reports the live database's version and integrity without opening
// it for writing.
func Inspect(ctx context.Context, dbPath string) (StatusReport, error) {
	supported, err := SupportedSchemaVersion(ctx)
	if err != nil {
		return StatusReport{}, err
	}
	rep := StatusReport{DBPath: dbPath, SupportedSchemaVersion: supported, Issues: []string{}, Counts: map[string]int{}}
	info, statErr := os.Stat(dbPath)
	if statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return StatusReport{}, fmt.Errorf("stat Core database: %w", statErr)
		}
		rep.MigrationState = "missing"
		rep.Issues = append(rep.Issues, "Core database does not exist")
		rep.Integrity = "not_checked"
		return rep, nil
	}
	if !info.Mode().IsRegular() {
		return StatusReport{}, fmt.Errorf("Core database path is not a regular file")
	}
	rep.Exists = true

	backup, err := sqlitecore.VerifyBackup(ctx, dbPath)
	if err != nil {
		rep.MigrationState = "unknown"
		rep.Issues = append(rep.Issues, "not an initialized Core database: "+err.Error())
		rep.Integrity = "not_checked"
		return rep, nil
	}
	rep.SchemaVersion = backup.SchemaVersion
	rep.Integrity = backup.Integrity
	rep.IntegrityOK = backup.Integrity == "ok"
	rep.Counts = map[string]int{
		"memories": backup.Memories, "memory_fts": backup.MemoryFTS,
		"memory_vectors": backup.MemoryVectors, "memory_operations": backup.MemoryOps,
	}
	switch {
	case backup.SchemaVersion < supported:
		rep.MigrationState = "behind"
		rep.Issues = append(rep.Issues, fmt.Sprintf("schema version %d is behind supported version %d", backup.SchemaVersion, supported))
	case backup.SchemaVersion > supported:
		rep.MigrationState = "ahead"
		rep.Issues = append(rep.Issues, fmt.Sprintf("schema version %d is newer than supported version %d", backup.SchemaVersion, supported))
	default:
		rep.MigrationState = "current"
	}
	if !rep.IntegrityOK {
		rep.Issues = append(rep.Issues, "SQLite integrity_check failed")
	}
	rep.Ready = rep.MigrationState == "current" && rep.IntegrityOK
	return rep, nil
}

// CheckMigration validates migration readiness by snapshotting the live
// database, migrating only the snapshot, and re-checking integrity. An
// optional real upgrade remains a separate, explicit operator action.
func CheckMigration(ctx context.Context, dbPath string) (MigrationReport, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return MigrationReport{}, fmt.Errorf("stat Core database: %w", err)
	}
	supported, err := SupportedSchemaVersion(ctx)
	if err != nil {
		return MigrationReport{}, err
	}
	beforeHash, err := fileHash(dbPath)
	if err != nil {
		return MigrationReport{}, err
	}

	dir, err := os.MkdirTemp("", "hippora-upgrade-check-")
	if err != nil {
		return MigrationReport{}, fmt.Errorf("create migration check directory: %w", err)
	}
	defer os.RemoveAll(dir)
	snapshot := filepath.Join(dir, "candidate.db")
	if err := snapshotDB(ctx, dbPath, snapshot); err != nil {
		return MigrationReport{}, err
	}

	rep := MigrationReport{
		SourceDB: dbPath, SupportedSchemaVersion: supported,
		Notes: []string{"migrations were applied only to a disposable snapshot"},
	}
	before, err := sqlitecore.VerifyBackup(ctx, snapshot)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("verify snapshot: %w", err)
	}
	rep.BeforeSchemaVersion = before.SchemaVersion
	rep.BeforeIntegrity = before.Integrity

	candidate, err := sqlitecore.Open(ctx, snapshot)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("migrate snapshot: %w", err)
	}
	audit, auditErr := sqlitecore.AuditIntegrity(ctx, candidate)
	if closeErr := candidate.Close(); auditErr == nil {
		auditErr = closeErr
	}
	if auditErr != nil {
		return MigrationReport{}, fmt.Errorf("audit migrated snapshot: %w", auditErr)
	}
	after, err := sqlitecore.VerifyBackup(ctx, snapshot)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("verify migrated snapshot: %w", err)
	}
	rep.AfterSchemaVersion = after.SchemaVersion
	rep.AfterIntegrity = after.Integrity
	rep.IntegrityOK = audit.OK && after.Integrity == "ok"

	afterHash, err := fileHash(dbPath)
	if err != nil {
		return MigrationReport{}, err
	}
	rep.SourceUnchanged = beforeHash == afterHash
	rep.OK = rep.SourceUnchanged && rep.IntegrityOK &&
		rep.BeforeSchemaVersion <= supported && rep.AfterSchemaVersion == supported
	if !rep.SourceUnchanged {
		rep.Notes = append(rep.Notes, "ERROR: source database changed during check")
	}
	return rep, nil
}

// snapshotDB makes a consistent copy without writing to the source. VACUUM INTO
// works on a read-only connection; the byte-copy fallback covers builds where
// the SQLite driver disallows it.
func snapshotDB(ctx context.Context, source, dest string) error {
	if ro, err := sqlitecore.OpenReadOnly(ctx, source); err == nil {
		vacuumErr := sqlitecore.BackupTo(ctx, ro, dest)
		closeErr := ro.Close()
		if vacuumErr == nil {
			return closeErr
		}
		_ = os.Remove(dest)
		if closeErr != nil {
			return closeErr
		}
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("read Core database snapshot source: %w", err)
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		return fmt.Errorf("write Core database snapshot: %w", err)
	}
	return nil
}

func fileHash(path string) ([32]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(b), nil
}
