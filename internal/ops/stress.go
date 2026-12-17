package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// StressConfig controls a self-contained concurrency drill. WorkDir, when
// empty, is created with os.MkdirTemp and removed unless KeepDB is set. The
// drill never accepts an existing database path, so production data cannot be
// touched.
type StressConfig struct {
	WorkDir             string
	Readers             int
	Writers             int
	IterationsPerWriter int
	Duration            time.Duration // soft deadline; 0 means run all iterations
	KeepDB              bool
}

// StressReport is the INF-006 evidence bundle. LockContention counts
// SQLITE_BUSY / "database is locked" failures, which are expected under
// write contention and are distinct from real write errors.
type StressReport struct {
	Writers        int      `json:"writers"`
	Readers        int      `json:"readers"`
	WritesOK       int64    `json:"writes_ok"`
	ReadsOK        int64    `json:"reads_ok"`
	WriteErrors    int64    `json:"write_errors"`
	ReadErrors     int64    `json:"read_errors"`
	LockContention int64    `json:"lock_contention"`
	IntegrityOK    bool     `json:"integrity_ok"`
	MemoryCount    int      `json:"memory_count"`
	OperationCount int      `json:"operation_count"`
	DurationMS     int64    `json:"duration_ms"`
	DBPath         string   `json:"db_path"`
	ErrorSamples   []string `json:"error_samples,omitempty"`
}

// RunStress opens a fresh temporary Core database, then runs concurrent
// writers (memory + matching operation in one transaction) and readers
// (FTS scope search) against it. After all goroutines finish, a read-only
// integrity audit and row counts verify that contention did not corrupt data
// or drop writes.
func RunStress(ctx context.Context, cfg StressConfig) (StressReport, error) {
	report := StressReport{}
	workDir := cfg.WorkDir
	ownedDir := workDir == ""
	if ownedDir {
		dir, err := os.MkdirTemp("", "hippora-core-stress-")
		if err != nil {
			return report, fmt.Errorf("create stress work directory: %w", err)
		}
		workDir = dir
	}
	if ownedDir && !cfg.KeepDB {
		defer func() { _ = os.RemoveAll(workDir) }()
	}
	report.DBPath = filepath.Join(workDir, "stress.db")
	if cfg.Readers <= 0 {
		cfg.Readers = 2
	}
	if cfg.Writers <= 0 {
		cfg.Writers = 4
	}
	if cfg.IterationsPerWriter <= 0 {
		cfg.IterationsPerWriter = 50
	}
	report.Writers, report.Readers = cfg.Writers, cfg.Readers

	store, err := sqlitecore.Open(ctx, report.DBPath)
	if err != nil {
		return report, fmt.Errorf("open stress Core database: %w", err)
	}
	start := time.Now()
	var deadline time.Time
	if cfg.Duration > 0 {
		deadline = start.Add(cfg.Duration)
	}
	keepRunning := func() bool {
		return ctx.Err() == nil && (deadline.IsZero() || time.Now().Before(deadline))
	}

	var (
		mu           sync.Mutex
		errorSamples []string
		samples      = func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			if len(errorSamples) < 8 {
				errorSamples = append(errorSamples, fmt.Sprintf(format, args...))
			}
		}
		lockCount atomic.Int64
	)
	classifyError := func(err error) {
		if err == nil {
			return
		}
		message := err.Error()
		if strings.Contains(strings.ToLower(message), "locked") ||
			strings.Contains(strings.ToUpper(message), "SQLITE_BUSY") {
			lockCount.Add(1)
		}
		samples("stress error: %s", message)
	}

	gate := make(chan struct{})
	var wg sync.WaitGroup
	for w := 0; w < cfg.Writers; w++ {
		wg.Add(1)
		go func(writer int) {
			defer wg.Done()
			<-gate
			for i := 0; i < cfg.IterationsPerWriter && keepRunning(); i++ {
				id := fmt.Sprintf("stress-%02d-%04d", writer, i)
				memory, operation := NewSeedMemory(id)
				err := store.WithinTransaction(ctx, func(tx ports.Transaction) error {
					if e := tx.Memories().CreateMemory(ctx, memory); e != nil {
						return e
					}
					return tx.Operations().AppendOperation(ctx, operation)
				})
				if err != nil {
					atomic.AddInt64(&report.WriteErrors, 1)
					classifyError(err)
					continue
				}
				atomic.AddInt64(&report.WritesOK, 1)
			}
		}(w)
	}
	for r := 0; r < cfg.Readers; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			request := domain.MemorySearchRequest{
				Query:         "Hippora recovery stress fixture memory",
				VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "ops-project"}},
				Limit:         10,
			}
			for keepRunning() {
				if _, err := store.SearchMemories(ctx, request); err != nil {
					atomic.AddInt64(&report.ReadErrors, 1)
					classifyError(err)
					continue
				}
				atomic.AddInt64(&report.ReadsOK, 1)
				if deadline.IsZero() {
					// Iteration-bounded runs stop readers with the writers.
					if atomic.LoadInt64(&report.WritesOK)+atomic.LoadInt64(&report.WriteErrors) >= int64(cfg.Writers*cfg.IterationsPerWriter) {
						return
					}
					time.Sleep(time.Millisecond)
				}
			}
		}()
	}
	close(gate)
	wg.Wait()
	if err := store.Close(); err != nil {
		return report, fmt.Errorf("close stress store: %w", err)
	}
	report.DurationMS = time.Since(start).Milliseconds()
	report.LockContention = lockCount.Load()
	report.ErrorSamples = errorSamples

	readOnly, err := sqlitecore.OpenReadOnly(ctx, report.DBPath)
	if err != nil {
		return report, fmt.Errorf("reopen stress database read-only: %w", err)
	}
	defer readOnly.Close()
	audit, err := sqlitecore.AuditIntegrity(ctx, readOnly)
	if err != nil {
		return report, fmt.Errorf("audit stress database: %w", err)
	}
	report.IntegrityOK = audit.OK
	report.MemoryCount = audit.Counts["memories"]
	report.OperationCount = audit.Counts["memory_operations"]
	for _, finding := range audit.Findings {
		samples("integrity finding %s: %d", finding.Check, finding.Count)
	}
	return report, nil
}

// StressAcceptable reports whether a drill meets the INF-006 acceptance bar:
// every attempted write was durable, reads succeeded, and the database stayed
// internally consistent. Lock contention alone is not a failure; it is
// evidence that the harness actually exercised contention.
func StressAcceptable(report StressReport) bool {
	return report.IntegrityOK &&
		report.WriteErrors == 0 && report.ReadErrors == 0 &&
		report.WritesOK > 0 && report.ReadsOK > 0 &&
		report.MemoryCount >= int(report.WritesOK) &&
		report.OperationCount >= int(report.WritesOK)
}
