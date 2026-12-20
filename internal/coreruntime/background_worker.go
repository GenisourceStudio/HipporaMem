package coreruntime

import (
	"context"
	"log/slog"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	bworker "hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
)

// buildBackgroundWorker assembles the in-process Background Worker for the
// standalone Core HTTP runtime (opt-in). Mirrors cmd/hippora-background's
// default wiring: lifecycle + index + expire + decay tasks and the persistent
// dreaming proposal store. It does NOT start the ticker (see StartWorker).
func buildBackgroundWorker(store *sqlitecore.Store, memories *coreapp.MemoryService, o BackgroundWorkerOptions) *bworker.Worker {
	interval := o.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	batch := o.BatchSize
	if batch <= 0 {
		batch = 100
	}
	env := bworker.Env{
		Store: store, Cursor: store, Memories: memories,
		Dreaming:    sqlitedreaming.Open(store.SQLHandle()),
		IndexRunner: sqlitecore.NewIndexRunner(store),
		Evidence:    bworker.SourceRefEvidence{},
		Logger:      slog.Default(),
	}
	tasks := make([]bworker.Task, 0)
	if o.Tasks.Dedup {
		tasks = append(tasks, &bworker.DedupTask{})
	}
	if o.Tasks.Conflict {
		tasks = append(tasks, &bworker.ConflictTask{})
	}
	if o.Tasks.Lifecycle {
		tasks = append(tasks, &bworker.LifecycleTask{})
	}
	globals := make([]bworker.GlobalTask, 0)
	if o.Tasks.Index {
		globals = append(globals, &bworker.IndexTask{})
	}
	if o.Tasks.Expire {
		globals = append(globals, &bworker.ExpireTask{})
	}
	if o.Tasks.Decay && o.DecayHalfLifeDays > 0 {
		globals = append(globals, &bworker.DecayTask{HalfLifeDays: o.DecayHalfLifeDays, MinImportance: o.DecayFloor, GraceDays: o.DecayGraceDays})
	}
	return bworker.New(bworker.Config{Interval: interval, BatchSize: batch}, env, tasks, globals)
}

// startBackgroundWorker runs the worker ticker in a goroutine bound to the
// runtime's lifecycle (see Runtime.Close).
func (r *Runtime) startBackgroundWorker(ctx context.Context) {
	if r == nil || r.worker == nil {
		return
	}
	wctx, cancel := context.WithCancel(ctx)
	r.workerCancel = cancel
	go func() {
		if err := r.worker.Start(wctx); err != nil && err != context.Canceled {
			slog.Default().Error("background worker stopped", "err", err)
		}
	}()
}

// Worker exposes the in-process background worker (nil when disabled).
func (r *Runtime) Worker() *bworker.Worker {
	if r == nil {
		return nil
	}
	return r.worker
}
