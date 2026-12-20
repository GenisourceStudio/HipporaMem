package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions/dreaming"
	"hippora/internal/extensions/evidence"
	"hippora/internal/memoryintel"
)

// --- DedupTask -------------------------------------------------------------

// DedupTask compares a new Memory against same-scope neighbours and emits a
// dreaming Proposal when they look like the same fact. It never mutates data.
type DedupTask struct {
	MinScore float64
}

func (t *DedupTask) Name() string { return "dedup" }

func (t *DedupTask) ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error) {
	if env.Dreaming == nil {
		return nil, nil
	}
	neighbours, err := env.Store.SearchMemories(ctx, domain.MemorySearchRequest{
		Query: m.Content, VisibleScopes: []domain.Scope{m.Scope}, Limit: 10,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Outcome, 0)
	for _, other := range neighbours {
		if other.ID == m.ID {
			continue
		}
		ev := memoryintel.EvaluateDedup(m, other)
		if ev.Verdict == memoryintel.DedupDistinct {
			continue
		}
		if ev.Score < t.minScore() && ev.Verdict != memoryintel.DedupDuplicate {
			continue
		}
		if ev.Verdict == memoryintel.DedupNeedsReview && ev.Score < t.minScore() {
			continue
		}
		pair := []string{string(m.ID), string(other.ID)}
		sort.Strings(pair)
		p := dreaming.Proposal{
			ID:      "dedup-" + shortHash(pair[0]+"|"+pair[1]),
			ScopeID: m.Scope.ID + string(m.Scope.Type),
			Kind:    "merge", TargetIDs: pair,
			Rationale: fmt.Sprintf("possible duplicate (score %.2f, verdict %s)", ev.Score, ev.Verdict),
		}
		if err := env.Dreaming.Propose(ctx, p); err != nil {
			// existing proposal (duplicate id) → still record outcome
			return append(out, Outcome{Kind: OutcomeProposalCreated, TargetID: string(m.ID), Detail: p.ID}), nil
		}
		out = append(out, Outcome{Kind: OutcomeProposalCreated, TargetID: string(m.ID), Detail: p.ID})
	}
	return out, nil
}

func (t *DedupTask) minScore() float64 {
	if t.MinScore <= 0 {
		return 0.82
	}
	return t.MinScore
}

// --- ConflictTask ----------------------------------------------------------

// ConflictTask runs memoryintel.DetectConflicts over a new Memory and its
// same-scope neighbours. When an EvidenceSource is configured, the evidence
// records it returns are passed to DetectConflicts so that evidence-backed
// conflicts (and both sides' supporting/contradicting evidence) are preserved
// in the reviewable Conflict.
type ConflictTask struct{}

func (t *ConflictTask) Name() string { return "conflict" }

func (t *ConflictTask) ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error) {
	if env.Dreaming == nil {
		return nil, nil
	}
	neighbours, err := env.Store.SearchMemories(ctx, domain.MemorySearchRequest{
		Query: m.Content, VisibleScopes: []domain.Scope{m.Scope}, Limit: 10,
	})
	if err != nil {
		return nil, err
	}
	pool := append([]domain.Memory{m}, neighbours...)
	var records []evidence.Record
	if env.Evidence != nil {
		records, err = env.Evidence.RecordsFor(ctx, pool)
		if err != nil {
			return nil, fmt.Errorf("build evidence records: %w", err)
		}
	}
	conflicts, err := memoryintel.DetectConflicts(pool, records)
	if err != nil {
		return nil, err
	}
	out := make([]Outcome, 0, len(conflicts))
	for _, c := range conflicts {
		pair := []string{string(c.Left.Memory.ID), string(c.Right.Memory.ID)}
		sort.Strings(pair)
		p := dreaming.Proposal{
			ID:      "conflict-" + shortHash(pair[0]+"|"+pair[1]),
			ScopeID: m.Scope.ID + string(m.Scope.Type),
			Kind:    "refine", TargetIDs: pair,
			Rationale: fmt.Sprintf("possible conflict (%s): %s", c.Reason, c.ID),
		}
		_ = env.Dreaming.Propose(ctx, p)
		out = append(out, Outcome{Kind: OutcomeProposalCreated, TargetID: string(m.ID), Detail: p.ID})
	}
	return out, nil
}

// --- ConsolidationTask -----------------------------------------------------

// ConsolidationTask runs Matcher → Adjudicator → Prepare (immutable Plan) via
// the consolidation Service when configured. It never auto-executes.
type ConsolidationTask struct{}

func (t *ConsolidationTask) Name() string { return "consolidation" }

func (t *ConsolidationTask) ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error) {
	if env.Consolidation == nil {
		return nil, nil
	}
	// Use the Memory content as candidate. The consolidation service matches
	// against existing memories; the idempotency key makes replay safe.
	candidate := domain.MemoryCandidate{
		Type: m.Type, Content: m.Content, Importance: m.Importance, Confidence: m.Confidence,
		Tags: m.Tags, Entities: m.Entities,
	}
	key := "bg-consolidate-" + string(m.ID)
	if _, err := env.Consolidation.Prepare(ctx, m.Scope, candidate, key); err != nil {
		return nil, err
	}
	return []Outcome{{Kind: OutcomePlanPrepared, TargetID: string(m.ID), Detail: key}}, nil
}

// --- LifecycleTask ---------------------------------------------------------

// LifecycleTask promotes candidate Memories to active. It only acts on
// Memories created in the candidate status.
type LifecycleTask struct{}

func (t *LifecycleTask) Name() string { return "lifecycle" }

func (t *LifecycleTask) ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error) {
	if env.Memories == nil {
		return nil, nil
	}
	if m.Status != domain.MemoryStatusCandidate {
		return nil, nil
	}
	if _, err := env.Memories.Restore(ctx, m.ID, "bg-lifecycle-promote-"+string(m.ID)); err != nil {
		return nil, err
	}
	return []Outcome{{Kind: OutcomeStateChanged, TargetID: string(m.ID), Detail: "candidate->active"}}, nil
}

// --- IndexTask ------------------------------------------------------------

// IndexTask runs the Core integrity audit and repairs FTS drift by rebuilding
// the derived FTS index when drift is detected. It is a GlobalTask.
type IndexTask struct{}

func (t *IndexTask) Name() string { return "index" }

func (t *IndexTask) Run(ctx context.Context, env Env) ([]Outcome, error) {
	if env.IndexRunner == nil {
		return nil, nil
	}
	_, changed, err := env.IndexRunner.CheckAndRepair(ctx)
	if err != nil {
		return nil, err
	}
	if changed {
		return []Outcome{{Kind: OutcomeIndexRebuilt, Detail: "fts/vector drift repaired"}}, nil
	}
	return nil, nil
}

// --- ReinforceTask ---------------------------------------------------------

// ReinforceTask turns access_count increments into confidence updates (low
// frequency). It is a GlobalTask; a no-op when disabled.
type ReinforceTask struct {
	Threshold int64
}

func (t *ReinforceTask) Name() string { return "reinforce" }

func (t *ReinforceTask) Run(ctx context.Context, env Env) ([]Outcome, error) {
	if env.Reinforcer == nil {
		return nil, nil
	}
	n, err := env.Reinforcer.Reinforce(ctx)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return nil, nil
	}
	return []Outcome{{Kind: OutcomeStateChanged, Detail: fmt.Sprintf("reinforced %d memories", n)}}, nil
}

// --- helpers ----------------------------------------------------------------

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// timeNow is a test seam for deterministic timestamps.
var timeNow = func() time.Time { return time.Now().UTC() }
