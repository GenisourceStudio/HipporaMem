package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// Worker polls the jobs table for pending formation jobs and executes them.
// It supports lease-based claiming so a crashed worker's jobs are recovered by
// the next run, and bounded retries with backoff (docs 10 §9, docs 15 Task 0.8).
type Worker struct {
	store        storage.Store
	ingest       *IngestService
	summary      *SummaryService
	id           string
	leaseTTL     time.Duration
	pollInterval time.Duration
	logger       *slog.Logger
}

// WorkerOptions configures a Worker.
type WorkerOptions struct {
	// LeaseTTL is how long a claimed job's lease lasts before another worker
	// may reclaim it (default 1 minute).
	LeaseTTL time.Duration
	// PollInterval is how long to sleep when no job is available (default 1s).
	PollInterval time.Duration
}

// NewWorker builds a Worker.
func NewWorker(store storage.Store, ingest *IngestService, logger *slog.Logger, opts WorkerOptions) *Worker {
	if opts.LeaseTTL <= 0 {
		opts.LeaseTTL = time.Minute
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{
		store:        store,
		ingest:       ingest,
		id:           randomWorkerID(),
		leaseTTL:     opts.LeaseTTL,
		pollInterval: opts.PollInterval,
		logger:       logger,
	}
}

// WithSummaryService enables summary jobs. Without it, summary jobs are
// drained as unknown (completed without work).
func (w *Worker) WithSummaryService(s *SummaryService) *Worker {
	w.summary = s
	return w
}

// Run loops until ctx is cancelled, claiming and processing jobs.
func (w *Worker) Run(ctx context.Context) {
	w.logger.Info("worker started", "worker_id", w.id)
	for {
		select {
		case <-ctx.Done():
			w.logger.Info("worker stopping", "worker_id", w.id)
			return
		default:
		}

		processed := w.step(ctx)
		if !processed {
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.pollInterval):
			}
		}
	}
}

// step claims and processes at most one job, returning whether any work was
// done.
func (w *Worker) step(ctx context.Context) bool {
	job, err := w.store.Jobs().Claim(ctx, w.id, time.Now().Add(w.leaseTTL))
	if err != nil {
		var nf *storage.ErrNotFound
		if errors.As(err, &nf) {
			return false
		}
		w.logger.Warn("claim failed", "err", err)
		return false
	}

	w.logger.Info("processing job", "job_id", job.ID.String(), "type", job.JobType, "attempt", job.AttemptCount)

	switch job.JobType {
	case JobTypeFormation:
		w.processFormation(ctx, job)
	case JobTypeSummary:
		w.processSummary(ctx, job)
	default:
		w.logger.Warn("unknown job type", "job_id", job.ID.String(), "type", job.JobType)
		_ = w.store.Jobs().Complete(ctx, job.ID)
	}
	return true
}

func (w *Worker) processFormation(ctx context.Context, job *domain.Job) {
	eventIDStr, _ := job.Payload["event_id"].(string)
	text, _ := job.Payload["text"].(string)
	eventID := domain.ID(eventIDStr)

	if _, err := w.ingest.ProcessFormation(ctx, eventID, text); err != nil {
		w.logger.Error("formation failed", "job_id", job.ID.String(), "err", err)

		if job.AttemptCount >= job.MaxAttempts {
			w.logger.Error("job exhausted retries", "job_id", job.ID.String(), "attempts", job.AttemptCount)
			_ = w.store.Jobs().Complete(ctx, job.ID) // terminal: mark done to avoid infinite retry
			return
		}

		// Backoff: exponential, capped.
		retryAt := time.Now().Add(backoffFor(job.AttemptCount))
		if err := w.store.Jobs().Fail(ctx, job.ID, err.Error(), retryAt); err != nil {
			w.logger.Warn("fail job failed", "job_id", job.ID.String(), "err", err)
		}
		return
	}

	if err := w.store.Jobs().Complete(ctx, job.ID); err != nil {
		w.logger.Warn("complete job failed", "job_id", job.ID.String(), "err", err)
	}
}

// processSummary runs the summary-distillation job. Payload carries the
// serialized SummaryTurns plus scope; the service generates and persists facts.
func (w *Worker) processSummary(ctx context.Context, job *domain.Job) {
	if w.summary == nil {
		w.logger.Warn("summary job but no SummaryService configured", "job_id", job.ID.String())
		_ = w.store.Jobs().Complete(ctx, job.ID)
		return
	}

	raw, ok := job.Payload["input"].(string)
	if !ok {
		w.logger.Error("summary job missing input", "job_id", job.ID.String())
		_ = w.store.Jobs().Complete(ctx, job.ID)
		return
	}
	var in SummaryJobInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		w.logger.Error("decode summary job", "job_id", job.ID.String(), "err", err)
		_ = w.store.Jobs().Complete(ctx, job.ID)
		return
	}

	if _, err := w.summary.Generate(ctx, in.AgentID, in.ProjectID, in.Turns); err != nil {
		w.logger.Error("summary failed", "job_id", job.ID.String(), "err", err)
		if job.AttemptCount >= job.MaxAttempts {
			_ = w.store.Jobs().Complete(ctx, job.ID)
			return
		}
		retryAt := time.Now().Add(backoffFor(job.AttemptCount))
		_ = w.store.Jobs().Fail(ctx, job.ID, err.Error(), retryAt)
		return
	}
	if err := w.store.Jobs().Complete(ctx, job.ID); err != nil {
		w.logger.Warn("complete summary job failed", "job_id", job.ID.String(), "err", err)
	}
}

func backoffFor(attempt int) time.Duration {
	d := time.Duration(1<<uint(attempt)) * time.Second
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}

func randomWorkerID() string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	for i := range b {
		b[i] = letters[rand.Intn(len(letters))]
	}
	return "worker-" + string(b)
}
