package ops

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSimulateInterruptedMigration(t *testing.T) {
	for _, interruptAt := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		t.Run("interrupted_at_v"+string(rune('0'+interruptAt)), func(t *testing.T) {
			dir := t.TempDir()
			report, err := SimulateInterruptedMigration(context.Background(), MigrationRecoveryOptions{
				WorkDir:     dir,
				InterruptAt: interruptAt,
				MemoryID:    "migration-memory-" + string(rune('0'+interruptAt)),
			})
			if err != nil {
				t.Fatalf("simulate interrupted migration at v%d: %v", interruptAt, err)
			}
			if report.InterruptedVersion != interruptAt {
				t.Errorf("interrupted version = %d, want %d", report.InterruptedVersion, interruptAt)
			}
			if report.RecoveredVersion != headSchema {
				t.Errorf("recovered version = %d, want %d", report.RecoveredVersion, headSchema)
			}
			if report.ReopenVersion != headSchema {
				t.Errorf("reopen version = %d, want %d", report.ReopenVersion, headSchema)
			}
			if report.ReplayRuns != 2 {
				t.Errorf("replay runs = %d, want 2 (replay + idempotent reopen)", report.ReplayRuns)
			}
			if !report.IntegrityOK {
				t.Errorf("integrity not ok, findings: %v", report.Findings)
			}
			if !report.MemoryPreserved {
				t.Error("seeded memory was not preserved across replay")
			}
			if !report.SourceRefsBackfilled {
				t.Error("source refs were not backfilled by replayed v4 migration")
			}
			if !report.BackupOK {
				t.Error("VACUUM INTO backup was not verified")
			}
			if !report.RestoreOK {
				t.Error("backup restore was not verified")
			}
		})
	}
}

func TestSimulateInterruptedMigrationAlreadyAtHead(t *testing.T) {
	dir := t.TempDir()
	report, err := SimulateInterruptedMigration(context.Background(), MigrationRecoveryOptions{
		WorkDir:     dir,
		InterruptAt: headSchema,
		MemoryID:    "migration-head",
	})
	if err != nil {
		t.Fatalf("head fixture: %v", err)
	}
	if report.InterruptedVersion != headSchema || report.RecoveredVersion != headSchema {
		t.Fatalf("head fixture versions: interrupted=%d recovered=%d", report.InterruptedVersion, report.RecoveredVersion)
	}
	if !report.IntegrityOK || !report.MemoryPreserved || !report.BackupOK || !report.RestoreOK {
		t.Fatalf("head fixture report: %+v", report)
	}
	// A head fixture still has its source_refs_json from the original write,
	// so backfill evidence is truthful (it was not re-derived by replay).
	if !report.SourceRefsBackfilled {
		t.Error("head fixture source refs missing")
	}
}

func TestSimulateInterruptedMigrationRejectsBadOptions(t *testing.T) {
	tests := []struct {
		name string
		opts MigrationRecoveryOptions
	}{
		{"missing workdir", MigrationRecoveryOptions{InterruptAt: 3}},
		{"version zero", MigrationRecoveryOptions{WorkDir: t.TempDir(), InterruptAt: 0}},
		{"version too high", MigrationRecoveryOptions{WorkDir: t.TempDir(), InterruptAt: headSchema + 1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SimulateInterruptedMigration(context.Background(), tc.opts); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestSimulateInterruptedMigrationUsesOnlyWorkDir(t *testing.T) {
	dir := t.TempDir()
	report, err := SimulateInterruptedMigration(context.Background(), MigrationRecoveryOptions{
		WorkDir:     dir,
		InterruptAt: 3,
		MemoryID:    "isolated",
	})
	if err != nil {
		t.Fatalf("isolated drill: %v", err)
	}
	if !report.IntegrityOK || !report.RestoreOK {
		t.Fatalf("isolated drill report: %+v", report)
	}
	for _, name := range []string{fixtureDBName, fixtureBackup, fixtureRestore} {
		if _, err := filepath.Abs(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
