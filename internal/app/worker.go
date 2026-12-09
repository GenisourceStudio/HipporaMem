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

// Worker polls the jobs table and executes queued work. It renews leases while
// work is running and fences state transitions by worker identity so an
// expired worker cannot overwrite a later claim.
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
	LeaseTTL     time.Duration
	PollInterval time.Duration
}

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
		store: store, ingest: ingest, id: randomWorkerID(),
		leaseTTL: opts.LeaseTTL, pollInterval: opts.PollInterval, logger: logger,
	}
}

// WithSummaryService enables summary jobs.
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
// done. A heartbeat keeps the lease alive during long LLM / embedding calls.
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

	workCtx, cancelWork := context.WithCancel(ctx)
	stopRenewal := make(chan struct{})
	renewalDone := make(chan struct{})
	go func() {
		defer close(renewalDone)
		interval := w.leaseTTL / 3
		if interval <= 0 {
			interval = time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopRenewal:
				return
			case <-ticker.C:
				if err := w.store.Jobs().RenewLease(ctx, job.ID, w.id, time.Now().Add(w.leaseTTL)); err != nil {
					if ctx.Err() == nil {
						w.logger.Warn("job lease renewal failed; cancelling work", "job_id", job.ID.String(), "err", err)
						cancelWork()
					}
					return
				}
			}
		}
	}()

	switch job.JobType {
	case JobTypeFormation:
		w.processFormation(workCtx, ctx, job)
	case JobTypeSummary:
		w.processSummary(workCtx, ctx, job)
	default:
		w.recordFailure(ctx, job, errors.New("unsupported job type: "+job.JobType))
	}

	close(stopRenewal)
	<-renewalDone
	cancelWork()
	return true
}

func (w *Worker) processFormation(workCtx, commitCtx context.Context, job *domain.Job) {
	eventIDStr, _ := job.Payload["event_id"].(string)
	text, _ := job.Payload["text"].(string)
	if w.ingest == nil {
		if eventIDStr != "" { w.recordFailure(commitCtx, job, errors.New("formation service is not configured"), domain.ID(eventIDStr)) } else { w.recordFailure(commitCtx, job, errors.New("formation service is not configured")) }
		return
	}
	if eventIDStr == "" || text == "" {
		if eventIDStr != "" { w.recordFailure(commitCtx, job, errors.New("formation job payload is missing event_id or text"), domain.ID(eventIDStr)) } else { w.recordFailure(commitCtx, job, errors.New("formation job payload is missing event_id or text")) }
		return
	}
	if _, err := w.ingest.ProcessFormation(workCtx, domain.ID(eventIDStr), text); err != nil {
		w.logger.Error("formation failed", "job_id", job.ID.String(), "err", err)
		w.recordFailure(commitCtx, job, err, domain.ID(eventIDStr))
		return
	}
	if err := w.completeFormation(commitCtx, job, domain.ID(eventIDStr)); err != nil {
		w.logger.Warn("complete formation job failed", "job_id", job.ID.String(), "err", err)
	}
}

func (w *Worker) processSummary(workCtx, commitCtx context.Context, job *domain.Job) {
	if w.summary == nil {
		w.recordFailure(commitCtx, job, errors.New("summary service is not configured"))
		return
	}
	raw, ok := job.Payload["input"].(string)
	if !ok || raw == "" {
		w.recordFailure(commitCtx, job, errors.New("summary job payload is missing input"))
		return
	}
	var in SummaryJobInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		w.recordFailure(commitCtx, job, err)
		return
	}
	if _, err := w.summary.Generate(workCtx, in.AgentID, in.ProjectID, in.Turns); err != nil {
		w.logger.Error("summary failed", "job_id", job.ID.String(), "err", err)
		w.recordFailure(commitCtx, job, err)
		return
	}
	if err := w.store.Jobs().Complete(commitCtx, job.ID, w.id); err != nil {
		w.logger.Warn("complete summary job failed", "job_id", job.ID.String(), "err", err)
	}
}

func (w *Worker) completeFormation(ctx context.Context, job *domain.Job, eventID domain.ID) error {
	return w.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if err := tx.Jobs().Complete(ctx, job.ID, w.id); err != nil {
			return err
		}
		return tx.Events().UpdateStatus(ctx, eventID, "processed")
	})
}

func (w *Worker) recordFailure(ctx context.Context, job *domain.Job, cause error, eventIDs ...domain.ID) {
	terminal := job.AttemptCount >= job.MaxAttempts
	retryAt := time.Now().Add(backoffFor(job.AttemptCount))
	if terminal {
		retryAt = time.Time{}
		w.logger.Error("job exhausted retries", "job_id", job.ID.String(), "attempts", job.AttemptCount, "cause", cause)
	}
	err := w.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if err := tx.Jobs().Fail(ctx, job.ID, w.id, cause.Error(), retryAt, terminal); err != nil {
			return err
		}
		if terminal && len(eventIDs) > 0 && eventIDs[0] != "" {
			return tx.Events().UpdateStatus(ctx, eventIDs[0], "failed")
		}
		return nil
	})
	if err != nil {
		w.logger.Warn("record job failure failed", "job_id", job.ID.String(), "err", err)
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
