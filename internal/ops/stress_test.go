package ops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunStressConcurrentReadsWrites(t *testing.T) {
	dir := t.TempDir()
	report, err := RunStress(context.Background(), StressConfig{
		WorkDir:             dir,
		Readers:             3,
		Writers:             4,
		IterationsPerWriter: 25,
	})
	if err != nil {
		t.Fatalf("run stress: %v", err)
	}
	if got := report.WritesOK + report.WriteErrors; got != 100 {
		t.Errorf("write attempts = %d, want 100", got)
	}
	if report.WritesOK != 100 {
		t.Errorf("writes_ok = %d, want 100 (samples: %v)", report.WritesOK, report.ErrorSamples)
	}
	if report.ReadsOK == 0 {
		t.Errorf("readers never completed a search (samples: %v)", report.ErrorSamples)
	}
	if report.MemoryCount != 100 || report.OperationCount != 100 {
		t.Errorf("durable rows memories=%d operations=%d, want 100/100", report.MemoryCount, report.OperationCount)
	}
	if !report.IntegrityOK {
		t.Errorf("integrity failed after stress: %v", report.ErrorSamples)
	}
	if !StressAcceptable(report) {
		t.Errorf("drill not acceptable: %+v", report)
	}
	if filepath.Dir(report.DBPath) != dir {
		t.Errorf("stress DB escaped work dir: %s", report.DBPath)
	}
}

func TestRunStressLongRunningDeadline(t *testing.T) {
	start := time.Now()
	report, err := RunStress(context.Background(), StressConfig{
		WorkDir:             t.TempDir(),
		Readers:             2,
		Writers:             2,
		IterationsPerWriter: 100000,
		Duration:            200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("run time-bounded stress: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("time-bounded drill ran too long: %s", elapsed)
	}
	if report.DurationMS < 100 {
		t.Errorf("duration_ms = %d, want >= 100", report.DurationMS)
	}
	if report.WritesOK == 0 || report.ReadsOK == 0 {
		t.Errorf("no work observed: writes=%d reads=%d", report.WritesOK, report.ReadsOK)
	}
	if !report.IntegrityOK {
		t.Errorf("integrity failed in long-running drill: %v", report.ErrorSamples)
	}
}

func TestRunStressCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RunStress(ctx, StressConfig{
		WorkDir:             t.TempDir(),
		Readers:             1,
		Writers:             1,
		IterationsPerWriter: 10,
	})
	if err == nil {
		t.Fatal("expected cancelled context to abort the drill")
	}
}

func TestRunStressCleansOwnTempDatabase(t *testing.T) {
	report, err := RunStress(context.Background(), StressConfig{
		Writers:             1,
		Readers:             1,
		IterationsPerWriter: 2,
	})
	if err != nil {
		t.Fatalf("run isolated stress: %v", err)
	}
	if report.DBPath == "" {
		t.Fatal("report has no DB path")
	}
	if _, err := os.Stat(report.DBPath); !os.IsNotExist(err) {
		t.Fatalf("temporary stress DB was not removed: %s (stat err=%v)", report.DBPath, err)
	}
}

func TestStressAcceptable(t *testing.T) {
	good := StressReport{IntegrityOK: true, WritesOK: 10, ReadsOK: 10, MemoryCount: 10, OperationCount: 10}
	if !StressAcceptable(good) {
		t.Error("clean report rejected")
	}
	bad := good
	bad.IntegrityOK = false
	if StressAcceptable(bad) {
		t.Error("integrity failure accepted")
	}
	bad = good
	bad.MemoryCount = 9
	if StressAcceptable(bad) {
		t.Error("lost write accepted")
	}
	bad = good
	bad.ReadErrors = 1
	if StressAcceptable(bad) {
		t.Error("read error accepted")
	}
}
