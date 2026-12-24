package ops

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/ports"
)

// MigrationRecoveryReport is the evidence bundle produced by
// SimulateInterruptedMigration. It records the schema version observed at each
// stage so a caller can assert interruption, replay, idempotency and rollback
// without access to a real database.
type MigrationRecoveryReport struct {
	InterruptedVersion   int      `json:"interrupted_version"`
	RecoveredVersion     int      `json:"recovered_version"`
	ReopenVersion        int      `json:"reopen_version"`
	ReplayRuns           int      `json:"replay_runs"`
	IntegrityOK          bool     `json:"integrity_ok"`
	MemoryPreserved      bool     `json:"memory_preserved"`
	SourceRefsBackfilled bool     `json:"source_refs_backfilled"`
	BackupOK             bool     `json:"backup_ok"`
	RestoreOK            bool     `json:"restore_ok"`
	Findings             []string `json:"findings,omitempty"`
}

// MigrationRecoveryOptions configures the simulated interruption.
// WorkDir must be a caller-owned temporary directory. InterruptAt is the
// schema version the fixture is frozen at before replay (1..4; 5 means the
// fixture is already at head and no migration is replayed).
type MigrationRecoveryOptions struct {
	WorkDir     string
	InterruptAt int
	MemoryID    string
}

const (
	fixtureDBName  = "interrupted.db"
	fixtureBackup  = "recovery-backup.db"
	fixtureRestore = "restored.db"
	headSchema     = 10 // matches sqlitecore.schemaVersion
)

// SimulateInterruptedMigration performs the INF-002 recovery drill entirely
// on a temporary Core database:
//
//  1. create a fresh Core DB at schema head and seed one memory + operation;
//  2. take a verified VACUUM INTO backup (the rollback point);
//  3. downgrade the fixture to InterruptAt, simulating a crash between
//     migration transactions (each real migration is already transactional);
//  4. reopen through sqlitecore.Open, which replays the remaining migrations;
//  5. audit integrity, verify the memory and its source lineage survived;
//  6. reopen a second time to prove replay is idempotent;
//  7. restore the backup to a separate path and verify the rollback point.
//
// No production database path is ever accepted by this helper.
func SimulateInterruptedMigration(ctx context.Context, opts MigrationRecoveryOptions) (MigrationRecoveryReport, error) {
	report := MigrationRecoveryReport{}
	if strings.TrimSpace(opts.WorkDir) == "" {
		return report, fmt.Errorf("work directory is required")
	}
	if opts.InterruptAt < 1 || opts.InterruptAt > headSchema {
		return report, fmt.Errorf("interrupt version %d out of range [1,%d]", opts.InterruptAt, headSchema)
	}
	id := opts.MemoryID
	if id == "" {
		id = "migration-recovery-1"
	}
	dbPath := filepath.Join(opts.WorkDir, fixtureDBName)
	backupPath := filepath.Join(opts.WorkDir, fixtureBackup)
	restorePath := filepath.Join(opts.WorkDir, fixtureRestore)

	// 1. Build a canonical, seeded Core database and a verified backup.
	store, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		return report, fmt.Errorf("open seed Core database: %w", err)
	}
	memory, operation := NewSeedMemory(id)
	if err := store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		if e := tx.Memories().CreateMemory(ctx, memory); e != nil {
			return e
		}
		return tx.Operations().AppendOperation(ctx, operation)
	}); err != nil {
		_ = store.Close()
		return report, fmt.Errorf("seed migration fixture: %w", err)
	}
	if err := sqlitecore.BackupTo(ctx, store, backupPath); err != nil {
		_ = store.Close()
		return report, fmt.Errorf("snapshot rollback point: %w", err)
	}
	backupInfo, err := sqlitecore.VerifyBackup(ctx, backupPath)
	if err != nil {
		_ = store.Close()
		return report, fmt.Errorf("verify snapshot: %w", err)
	}
	if err := store.Close(); err != nil {
		return report, fmt.Errorf("close seed store: %w", err)
	}
	report.BackupOK = backupInfo.SchemaVersion == headSchema && backupInfo.Integrity == "ok"

	// 2. Simulate an interruption: roll the schema back to an earlier version.
	if err := downgradeFixture(ctx, dbPath, opts.InterruptAt); err != nil {
		return report, err
	}
	report.InterruptedVersion, err = querySchemaVersion(ctx, dbPath)
	if err != nil {
		return report, err
	}
	if report.InterruptedVersion != opts.InterruptAt {
		return report, fmt.Errorf("fixture interrupted at version %d, want %d", report.InterruptedVersion, opts.InterruptAt)
	}
	beforeReport, err := auditFixture(ctx, dbPath)
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, findingStrings(beforeReport)...)
	beforeCount, err := queryCount(ctx, dbPath, "SELECT COUNT(*) FROM memories")
	if err != nil {
		return report, err
	}

	// 3. Replay. sqlitecore.Open applies every remaining migration.
	replayed, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		return report, fmt.Errorf("replay migrations to head: %w", err)
	}
	_ = replayed.Close()
	report.RecoveredVersion, err = querySchemaVersion(ctx, dbPath)
	if err != nil {
		return report, err
	}
	report.ReplayRuns++
	afterReport, err := auditFixture(ctx, dbPath)
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, findingStrings(afterReport)...)
	report.IntegrityOK = beforeReport.OK && afterReport.OK
	afterCount, err := queryCount(ctx, dbPath, "SELECT COUNT(*) FROM memories")
	if err != nil {
		return report, err
	}
	report.MemoryPreserved = beforeCount == afterCount && afterCount == 1
	gotID, err := queryString(ctx, dbPath, "SELECT id FROM memories WHERE id=?", id)
	if err != nil {
		return report, err
	}
	report.MemoryPreserved = report.MemoryPreserved && gotID == id
	sourceRefs, err := queryString(ctx, dbPath, "SELECT source_refs_json FROM memories WHERE id=?", id)
	if err != nil {
		return report, err
	}
	wantRefs := fmt.Sprintf(`["source://ops/%s"]`, id)
	report.SourceRefsBackfilled = sourceRefs == wantRefs

	// 4. Idempotency: a second Open must not re-apply or duplicate anything.
	again, err := sqlitecore.Open(ctx, dbPath)
	if err != nil {
		return report, fmt.Errorf("reopen after replay: %w", err)
	}
	_ = again.Close()
	report.ReplayRuns++
	report.ReopenVersion, err = querySchemaVersion(ctx, dbPath)
	if err != nil {
		return report, err
	}
	reopenReport, err := auditFixture(ctx, dbPath)
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, findingStrings(reopenReport)...)
	report.IntegrityOK = report.IntegrityOK && reopenReport.OK
	reopenCount, err := queryCount(ctx, dbPath, "SELECT COUNT(*) FROM memories")
	if err != nil {
		return report, err
	}
	report.MemoryPreserved = report.MemoryPreserved && reopenCount == afterCount

	// 5. Rollback: restore the pre-interruption backup to a fresh path.
	restoredInfo, err := sqlitecore.RestoreBackup(ctx, backupPath, restorePath)
	if err != nil {
		return report, fmt.Errorf("restore rollback point: %w", err)
	}
	restoredCount, err := queryCount(ctx, restorePath, "SELECT COUNT(*) FROM memories")
	if err != nil {
		return report, err
	}
	report.RestoreOK = restoredInfo.SchemaVersion == headSchema &&
		restoredInfo.Integrity == "ok" && restoredCount == 1

	return report, nil
}

// downgradeFixture removes the columns introduced by migrations above target
// and deletes their version rows. A real interruption observed during the
// migration rollout has exactly this shape: every committed migration is
// atomic, so a crash leaves a prefix of the version sequence applied.
func downgradeFixture(ctx context.Context, path string, target int) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("open fixture for downgrade: %w", err)
	}
	defer db.Close()
	steps := []struct {
		above int
		stmt  string
	}{
		{9, "DROP TABLE review_proposal_events"},
		{9, "DROP TABLE review_proposals"},
		{8, "DROP TABLE worker_cursor"},
		{7, "DROP INDEX idx_memories_source_record"},
		{7, "ALTER TABLE memories DROP COLUMN source_record_id"},
		{7, "DROP TABLE raw_records"},
		{5, "ALTER TABLE memories DROP COLUMN valid_until"},
		{5, "ALTER TABLE memories DROP COLUMN valid_from"},
		{4, "ALTER TABLE memories DROP COLUMN source_refs_json"},
		{3, "ALTER TABLE memory_operations DROP COLUMN result_status"},
		{3, "ALTER TABLE memory_operations DROP COLUMN plan_id"},
		{2, "ALTER TABLE memory_operations DROP COLUMN fingerprint"},
		{2, "ALTER TABLE memory_operations DROP COLUMN result_object_id"},
	}
	for _, step := range steps {
		if target >= step.above {
			continue
		}
		if _, err := db.ExecContext(ctx, step.stmt); err != nil {
			return fmt.Errorf("simulate interruption before v%d (%s): %w", step.above, step.stmt, err)
		}
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM core_schema_migrations WHERE version > ?", target); err != nil {
		return fmt.Errorf("rewind migration ledger: %w", err)
	}
	return nil
}

func findingStrings(report sqlitecore.IntegrityReport) []string {
	out := make([]string, 0, len(report.Findings))
	for _, f := range report.Findings {
		out = append(out, fmt.Sprintf("%s:%d", f.Check, f.Count))
	}
	return out
}

func auditFixture(ctx context.Context, path string) (sqlitecore.IntegrityReport, error) {
	store, err := sqlitecore.OpenReadOnly(ctx, path)
	if err != nil {
		return sqlitecore.IntegrityReport{}, fmt.Errorf("open fixture read-only: %w", err)
	}
	defer store.Close()
	report, err := sqlitecore.AuditIntegrity(ctx, store)
	if err != nil {
		return report, fmt.Errorf("audit fixture: %w", err)
	}
	return report, nil
}

func querySchemaVersion(ctx context.Context, path string) (int, error) {
	var version int
	err := withFixtureDB(ctx, path, func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM core_schema_migrations").Scan(&version)
	})
	if err != nil {
		return 0, fmt.Errorf("read fixture schema version: %w", err)
	}
	return version, nil
}

func queryCount(ctx context.Context, path, query string) (int, error) {
	var count int
	err := withFixtureDB(ctx, path, func(db *sql.DB) error {
		return db.QueryRowContext(ctx, query).Scan(&count)
	})
	if err != nil {
		return 0, fmt.Errorf("count fixture rows: %w", err)
	}
	return count, nil
}

func queryString(ctx context.Context, path, query string, args ...any) (string, error) {
	var value string
	err := withFixtureDB(ctx, path, func(db *sql.DB) error {
		e := db.QueryRowContext(ctx, query, args...).Scan(&value)
		if e == sql.ErrNoRows {
			value = ""
			return nil
		}
		return e
	})
	if err != nil {
		return "", fmt.Errorf("read fixture value: %w", err)
	}
	return value, nil
}

// withFixtureDB scopes every helper read to a short-lived read-only handle.
func withFixtureDB(ctx context.Context, path string, fn func(*sql.DB) error) error {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db)
}
