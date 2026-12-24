package worker

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/extensions/evidence"
)

// --- ExpireTask -------------------------------------------------------------

// ExpireTask is a GlobalTask: active Memories whose factual validity window
// (ValidUntil) has elapsed are transitioned to the expired status (expired
// Memories are excluded from default retrieval, kept for historical queries).
type ExpireTask struct {
	Now func() time.Time
}

func (t *ExpireTask) Name() string { return "expire" }

func (t *ExpireTask) now() time.Time {
	if t.Now != nil {
		return t.Now().UTC()
	}
	return time.Now().UTC()
}

func (t *ExpireTask) Run(ctx context.Context, env Env) ([]Outcome, error) {
	if env.Memories == nil || env.Store == nil {
		return nil, nil
	}
	now := t.now()
	out := make([]Outcome, 0)
	err := scanAllMemories(ctx, env, 200, func(m domain.Memory) error {
		if m.Status != domain.MemoryActive || m.ValidUntil == nil || m.ValidUntil.After(now) {
			return nil
		}
		key := "bg-expire-" + string(m.ID) + "-" + m.ValidUntil.UTC().Format(time.RFC3339)
		if _, err := env.Memories.Expire(ctx, m.ID, key); err != nil {
			return err
		}
		out = append(out, Outcome{Kind: OutcomeStateChanged, TargetID: string(m.ID), Detail: "active->expired (valid_until elapsed)"})
		return nil
	})
	return out, err
}

// --- DecayTask ---------------------------------------------------------------

// DecayTask is a GlobalTask: it lowers the retrieval priority (Importance) of
// aging Memories with an exponential half-life: importance *= 2^(-ageDays/halfLife).
// It stops at MinImportance (never reaches zero) and never touches facts whose
// status is not active. Decay is a ranking signal only; it is NOT expiration
// and NOT a confidence (fact truth) judgment.
type DecayTask struct {
	Now           func() time.Time
	HalfLifeDays  float64 // <=0 = disabled
	MinImportance float64 // floor, default 0.05
	GraceDays     float64 // no decay for memories younger than this
	TouchedBefore func() time.Time
}

func (t *DecayTask) Name() string { return "decay" }

func (t *DecayTask) now() time.Time {
	if t.Now != nil {
		return t.Now().UTC()
	}
	return time.Now().UTC()
}

func (t *DecayTask) Configured() bool { return t.HalfLifeDays > 0 }

func (t *DecayTask) Run(ctx context.Context, env Env) ([]Outcome, error) {
	if env.Memories == nil || env.Store == nil || t.HalfLifeDays <= 0 {
		return nil, nil
	}
	now := t.now()
	minImportance := t.MinImportance
	if minImportance <= 0 {
		minImportance = 0.05
	}
	out := make([]Outcome, 0)
	err := scanAllMemories(ctx, env, 200, func(m domain.Memory) error {
		if m.Status != domain.MemoryActive || m.Importance <= minImportance {
			return nil
		}
		// Age is measured from CreatedAt (creation of the fact), not UpdatedAt:
		// a decay update itself bumps UpdatedAt and would otherwise reset the
		// age to zero and stop further decay.
		ref := m.CreatedAt
		if ref.IsZero() {
			ref = m.UpdatedAt
		}
		if ref.IsZero() {
			return nil
		}
		ageDays := now.Sub(ref).Hours() / 24
		if ageDays <= t.GraceDays {
			return nil
		}
		factor := math.Pow(2, -(ageDays-t.GraceDays)/t.HalfLifeDays)
		next := m.Importance * factor
		if next < minImportance {
			next = minImportance
		}
		next = math.Round(next*1e6) / 1e6
		if next >= m.Importance-1e-9 {
			return nil
		}
		key := "bg-decay-" + string(m.ID) + "-" + ref.UTC().Format(time.RFC3339) + "-" + fmt.Sprintf("%.6f", next)
		if _, err := env.Memories.Update(ctx, m.ID, coreapp.UpdateMemoryInput{Importance: &next, IdempotencyKey: key}); err != nil {
			return err
		}
		out = append(out, Outcome{Kind: OutcomeStateChanged, TargetID: string(m.ID), Detail: fmt.Sprintf("importance %.4f->%.4f", m.Importance, next)})
		return nil
	})
	return out, err
}

// --- scan helper -------------------------------------------------------------

// scanAllMemories pages through every non-deleted Memory via the worker keyset
// scanner (independent of the per-tick cursor).
func scanAllMemories(ctx context.Context, env Env, limit int, fn func(domain.Memory) error) error {
	if env.Store == nil {
		return nil
	}
	sc, ok := env.Store.(workerScanner)
	if !ok {
		return nil
	}
	afterUpdatedAt := ""
	var afterID domain.MemoryID
	// Task processing may UPDATE the Memory (bumping UpdatedAt), which moves the
	// row to the end of the (updated_at, id) ordering and would re-scan it in the
	// same pass. Track visited IDs so each Memory is processed at most once per tick.
	seen := make(map[domain.MemoryID]bool)
	for {
		page, err := sc.ListMemoriesForWorker(ctx, afterUpdatedAt, afterID, limit)
		if err != nil {
			return fmt.Errorf("scan all memories: %w", err)
		}
		if len(page) == 0 {
			return nil
		}
		for i := range page {
			m := page[i]
			afterUpdatedAt = formatWorkerUpdatedAt(m.UpdatedAt)
			afterID = m.ID
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			if err := fn(m); err != nil {
				return err
			}
		}
		if len(page) < limit {
			return nil
		}
	}
}

// --- SourceRefEvidence -------------------------------------------------------

// SourceRefEvidence builds evidence.Record entries from each Memory's
// canonical SourceRefs: one supporting record per source ref, credibility =
// Memory.Confidence, excerpt = a short (<=200 chars) label of the Memory
// content. No raw session payload is copied. It never fabricates a
// "contradicts" record: those only come from an external evidence source.
type SourceRefEvidence struct{}

func (SourceRefEvidence) RecordsFor(ctx context.Context, memories []domain.Memory) ([]evidence.Record, error) {
	out := make([]evidence.Record, 0, len(memories))
	for _, m := range memories {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		excerpt := truncateRunes(strings.TrimSpace(m.Content), 200)
		for _, ref := range m.CanonicalSourceRefs() {
			if strings.TrimSpace(ref) == "" {
				continue
			}
			out = append(out, evidence.Record{
				ID: "ev:" + string(m.ID) + ":" + shortHash(ref), MemoryID: m.ID,
				SourceRef: ref, Excerpt: excerpt, Role: "supports", Credibility: evidence.Credibility(clamp01(m.Confidence)),
			})
		}
	}
	return out, nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// --- small helpers ---------------------------------------------------------

func roundFloat(v float64, digits int) float64 {
	p := math.Pow10(digits)
	return math.Round(v*p) / p
}
