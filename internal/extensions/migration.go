package extensions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Migration is one versioned, transactional migration owned by one Extension.
// It must never alter Core-owned tables (EXT-003); that boundary is a review
// contract enforced by naming and tests, not a runtime SQL parser.
type Migration struct {
	Version    int      `json:"version"`
	Statements []string `json:"statements"`
}

// MigrationSet is one extension's versioned migrations.
type MigrationSet struct {
	ExtensionID string      `json:"extension_id"`
	Migrations  []Migration `json:"migrations"`
}

func (s MigrationSet) Validate() error {
	if s.ExtensionID == "" {
		return errors.New("migration set extension id is required")
	}
	seen := map[int]bool{}
	for _, m := range s.Migrations {
		if m.Version <= 0 {
			return fmt.Errorf("extension %q migration version must be positive", s.ExtensionID)
		}
		if seen[m.Version] {
			return fmt.Errorf("extension %q duplicate migration version %d", s.ExtensionID, m.Version)
		}
		seen[m.Version] = true
		if len(m.Statements) == 0 {
			return fmt.Errorf("extension %q migration %d has no statements", s.ExtensionID, m.Version)
		}
	}
	return nil
}

// RunMigrations applies an extension's pending migrations using a ledger table
// dedicated to that extension (extension_migrations_<id>). A disabled
// extension is never migrated; migrations are transactional and idempotent.
func RunMigrations(ctx context.Context, db *sql.DB, set MigrationSet) (int, error) {
	if db == nil {
		return 0, errors.New("database is required")
	}
	if err := set.Validate(); err != nil {
		return 0, err
	}
	ledger := "extension_migrations_" + set.ExtensionID
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL
	)`, ledger)); err != nil {
		return 0, fmt.Errorf("create extension migration ledger: %w", err)
	}
	var current int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM "+ledger).Scan(&current); err != nil {
		return 0, err
	}
	applied := 0
	for _, m := range set.Migrations {
		if m.Version <= current {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return applied, err
		}
		for _, stmt := range m.Statements {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				_ = tx.Rollback()
				return applied, fmt.Errorf("extension %q migration %d: %w", set.ExtensionID, m.Version, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+ledger+"(version,applied_at) VALUES(?,strftime('%Y-%m-%dT%H:%M:%fZ','now'))", m.Version); err != nil {
			_ = tx.Rollback()
			return applied, err
		}
		if err := tx.Commit(); err != nil {
			return applied, err
		}
		applied++
	}
	return applied, nil
}

// ExtensionVersion returns the highest applied migration version for an
// extension (0 if none), without creating any tables.
func ExtensionVersion(ctx context.Context, db *sql.DB, extensionID string) (int, error) {
	if db == nil {
		return 0, errors.New("database is required")
	}
	if extensionID == "" {
		return 0, errors.New("extension id is required")
	}
	ledger := "extension_migrations_" + extensionID
	var exists int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", ledger).Scan(&exists); err != nil {
		return 0, err
	}
	if exists == 0 {
		return 0, nil
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM "+ledger).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
