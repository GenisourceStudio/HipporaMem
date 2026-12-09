package app

import (
	"context"
	"log/slog"
	"time"

	"hippora/internal/storage"
)

// SummaryTrigger accumulates turns per scope and fires a summary job when
// SoMem's dual threshold is met: enough tokens OR idle long enough. It keeps
// pending state in storage so a restart does not lose accumulated turns.
//
// We deliberately use token count (not turn count) because turn lengths vary
// wildly, and idle time (not a fixed schedule) because a conversation ending is
// the natural semantic boundary (docs 18 §10).
type SummaryTrigger struct {
	store    storage.Store
	summaries *SummaryService
	tokenThreshold int
	idleAfter      time.Duration
	checkInterval  time.Duration
	logger   *slog.Logger
	now      func() time.Time
}

// SummaryTriggerOptions configures thresholds.
type SummaryTriggerOptions struct {
	TokenThreshold int
	IdleAfter      time.Duration
	CheckInterval  time.Duration
}

// NewSummaryTrigger builds a trigger with sane defaults.
func NewSummaryTrigger(store storage.Store, summaries *SummaryService, opts SummaryTriggerOptions, logger *slog.Logger) *SummaryTrigger {
	if opts.TokenThreshold <= 0 { opts.TokenThreshold = 15000 }
	if opts.IdleAfter <= 0 { opts.IdleAfter = time.Hour }
	if opts.CheckInterval <= 0 { opts.CheckInterval = time.Minute }
	if logger == nil { logger = slog.Default() }
	return &SummaryTrigger{
		store: store, summaries: summaries,
		tokenThreshold: opts.TokenThreshold, idleAfter: opts.IdleAfter,
		checkInterval: opts.CheckInterval, logger: logger, now: time.Now,
	}
}

// Observe records a new turn for a scope. It is cheap and called from the
// online ingest path; no LLM call happens here.
func (t *SummaryTrigger) Observe(ctx context.Context, agentID, projectID string, turn storage.SummaryTurn) error {
	return t.store.SummaryPending().Append(
		ctx, agentID, projectID, turn, estimateTurnTokens(turn.Text), t.now(),
	)
}

// Check evaluates all pending scopes and enqueues summary jobs for those that
// crossed a threshold. Returns the number of jobs enqueued.
func (t *SummaryTrigger) Check(ctx context.Context) (int, error) {
	var batches []*storage.PendingSummary
	err := t.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		var err error
		batches, err = tx.SummaryPending().TakeReady(ctx, t.now(), t.tokenThreshold, t.idleAfter)
		if err != nil {
			return err
		}
		for _, batch := range batches {
			turns := make([]SummaryTurn, 0, len(batch.Turns))
			for _, turn := range batch.Turns {
				turns = append(turns, SummaryTurn{
					Speaker: turn.Speaker, DiaID: turn.DiaID,
					Text: turn.Text, SessionDate: turn.SessionDate,
				})
			}
			job, err := t.summaries.newJob(batch.AgentID, batch.ProjectID, turns)
			if err != nil {
				return err
			}
			if job == nil {
				continue
			}
			if err := tx.Jobs().Create(ctx, job); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	for _, batch := range batches {
		t.logger.Info("summary trigger fired", "agent", batch.AgentID, "project", batch.ProjectID,
			"turns", len(batch.Turns), "tokens", batch.Tokens)
	}
	return len(batches), nil
}

// Run loops calling Check until ctx is cancelled.
func (t *SummaryTrigger) Run(ctx context.Context) {
	t.logger.Info("summary trigger started", "token_threshold", t.tokenThreshold,
		"idle_after", t.idleAfter, "check_interval", t.checkInterval)
	ticker := time.NewTicker(t.checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.logger.Info("summary trigger stopping")
			return
		case <-ticker.C:
			if _, err := t.Check(ctx); err != nil {
				t.logger.Warn("summary trigger check", "err", err)
			}
		}
	}
}

// estimateTokens is a cheap chars/3 approximation, consistent with the rest
// of the codebase; no model call involved.
func estimateTurnTokens(s string) int { return len(s) / 3 }
