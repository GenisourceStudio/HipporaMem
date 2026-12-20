package coreruntime

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/consolidation/worker"
)

// TestBackgroundWorkerOptionWiresAnInProcessWorker verifies that a Runtime
// opened with BackgroundWorker enabled exposes a worker whose RunOnce works.
func TestBackgroundWorkerOptionWiresAnInProcessWorker(t *testing.T) {
	ctx := context.Background()
	rt, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "bw.db"), Options{
		BackgroundWorker: BackgroundWorkerOptions{Enabled: true, Interval: 0, BatchSize: 10,
			Tasks: worker.TaskConfig{Lifecycle: true, Index: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Worker() == nil {
		t.Fatal("expected an in-process worker to be wired")
	}
	if _, err := rt.Worker().RunOnce(ctx); err != nil {
		t.Fatalf("worker tick: %v", err)
	}
}

func TestBackgroundWorkerDisabledByDefault(t *testing.T) {
	ctx := context.Background()
	rt, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "bw-off.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Worker() != nil {
		t.Fatal("worker must be nil by default")
	}
}
