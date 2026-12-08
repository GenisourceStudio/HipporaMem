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
	pending, err := t.store.SummaryPending().List(ctx)
	if err != nil { return err }
	var found *storage.PendingSummary
	for _, p := range pending {
		if p.AgentID == agentID && p.ProjectID == projectID { found = p; break }
	}
	if found == nil {
		found = &storage.PendingSummary{AgentID: agentID, ProjectID: projectID}
	}
	found.Turns = append(found.Turns, turn)
	found.Tokens += estimateTurnTokens(turn.Text)
	found.LastMessageAt = t.now()
	return t.store.SummaryPending().Upsert(ctx, found)
}

// Check evaluates all pending scopes and enqueues summary jobs for those that
// crossed a threshold. Returns the number of jobs enqueued.
func (t *SummaryTrigger) Check(ctx context.Context) (int, error) {
	pending, err := t.store.SummaryPending().List(ctx)
	if err != nil { return 0, err }
	enqueued := 0
	for _, p := range pending {
		fire := p.Tokens >= t.tokenThreshold ||
			(len(p.Turns) > 0 && t.now().Sub(p.LastMessageAt) >= t.idleAfter)
		if !fire { continue }

		turns := make([]SummaryTurn, 0, len(p.Turns))
		for _, st := range p.Turns {
			turns = append(turns, SummaryTurn{Speaker: st.Speaker, DiaID: st.DiaID, Text: st.Text, SessionDate: st.SessionDate})
		}
		if err := t.summaries.Enqueue(ctx, p.AgentID, p.ProjectID, turns); err != nil {
			t.logger.Error("enqueue summary job", "agent", p.AgentID, "project", p.ProjectID, "err", err)
			continue
		}
		if err := t.store.SummaryPending().Delete(ctx, p.AgentID, p.ProjectID); err != nil {
			t.logger.Warn("clear pending summary", "agent", p.AgentID, "err", err)
		}
		enqueued++
		t.logger.Info("summary trigger fired", "agent", p.AgentID, "project", p.ProjectID,
			"turns", len(p.Turns), "tokens", p.Tokens)
	}
	return enqueued, nil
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
