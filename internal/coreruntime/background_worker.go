package coreruntime

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	"hippora/internal/consolidation/adapters/coreretrieval"
	"hippora/internal/consolidation/adapters/llmadjudicator"
	"hippora/internal/consolidation/adapters/sqliteplan"
	consolidationapp "hippora/internal/consolidation/application"
	consolidationports "hippora/internal/consolidation/ports"
	bworker "hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
)

// buildBackgroundWorker assembles the in-process Background Worker for the
// standalone Core HTTP runtime (opt-in). Mirrors cmd/hippora-background's
// default wiring: lifecycle + index + expire + decay tasks and the persistent
// dreaming proposal store. It does NOT start the ticker (see StartWorker).
func buildBackgroundWorker(ctx context.Context, dbPath string, store *sqlitecore.Store, memories *coreapp.MemoryService, retrieval *coreapp.RetrievalService, o BackgroundWorkerOptions) *bworker.Worker {
	interval := o.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	batch := o.BatchSize
	if batch <= 0 {
		batch = 100
	}
	var closers []io.Closer
	env := bworker.Env{
		Store: store, Cursor: store, Memories: memories,
		Dreaming:    sqlitedreaming.Open(store.SQLHandle()),
		IndexRunner: sqlitecore.NewIndexRunner(store),
		Evidence:    bworker.SourceRefEvidence{},
		Logger:      slog.Default(),
	}
	// Optional ConsolidationTask: Prepare-only service (Matcher -> LLM
	// Adjudicator -> immutable Plan). High-risk actions still require approval.
	if o.Tasks.Consolidation && o.Consolidation != nil {
		svc, plans, err := openWorkerConsolidation(ctx, dbPath, store, retrieval, o.Consolidation)
		if err != nil {
			slog.Default().Error("consolidation task disabled", "err", err)
		} else {
			env.Consolidation = svc
			closers = append(closers, plans)
		}
	}
	tasks := make([]bworker.Task, 0)
	if o.Tasks.Dedup {
		tasks = append(tasks, &bworker.DedupTask{})
	}
	if o.Tasks.Conflict {
		tasks = append(tasks, &bworker.ConflictTask{})
	}
	if o.Tasks.Consolidation && env.Consolidation != nil {
		tasks = append(tasks, &bworker.ConsolidationTask{})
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
	w := bworker.New(bworker.Config{Interval: interval, BatchSize: batch}, env, tasks, globals)
	if len(closers) > 0 {
		w.WithClosers(closers...)
	}
	return w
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

// openWorkerConsolidation builds the Prepare-only consolidation Service used
// by the worker's ConsolidationTask. It never auto-executes a plan.
func openWorkerConsolidation(ctx context.Context, dbPath string, store *sqlitecore.Store, retrieval *coreapp.RetrievalService, cfg *ConsolidationWorkerConfig) (*consolidationapp.Service, io.Closer, error) {
	if cfg == nil || cfg.LLMBaseURL == "" || cfg.LLMModel == "" {
		return nil, nil, fmt.Errorf("consolidation requires llm base_url and model")
	}
	client := llm.New(llm.Options{BaseURL: cfg.LLMBaseURL, Token: cfg.LLMToken, Model: cfg.LLMModel, Timeout: 60 * time.Second, MaxRetries: 1})
	matcher, err := coreretrieval.NewMatcher(retrieval)
	if err != nil {
		return nil, nil, fmt.Errorf("create consolidation matcher: %w", err)
	}
	provider, err := llmadjudicator.NewLLMProvider(client)
	if err != nil {
		return nil, nil, fmt.Errorf("create consolidation LLM provider: %w", err)
	}
	adjudicator, err := llmadjudicator.New(provider, cfg.MaxTokens)
	if err != nil {
		return nil, nil, fmt.Errorf("create consolidation adjudicator: %w", err)
	}
	plans, err := sqliteplan.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open consolidation plan repository: %w", err)
	}
	executor := coreapp.NewConsolidationExecutor(store, nil, nil)
	policy := consolidationports.ExecutionPolicy(consolidationports.AllowPreparedExecution{})
	if cfg.RequireApproval {
		policy = consolidationports.RequireHumanApproval{}
	}
	svc, err := consolidationapp.NewService(matcher, adjudicator, executor, consolidationapp.Options{
		MatchLimit: cfg.MatchLimit, MinConfidence: cfg.MinConfidence,
		PlanRepository: plans, ExecutionPolicy: policy,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create consolidation service: %w", err)
	}
	return svc, plans, nil
}
