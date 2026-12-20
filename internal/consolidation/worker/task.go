// Package worker implements the unified Background Worker from the early
// architecture's Background Plane: one process, one cursor, pluggable tasks
// (dedup, conflict, consolidation, lifecycle, index maintenance, reinforcement).
package worker

import (
	"context"
	"log/slog"

	consolidationapp "hippora/internal/consolidation/application"
	consolidationports "hippora/internal/consolidation/ports"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	"hippora/internal/extensions/dreaming"
	"hippora/internal/extensions/evidence"
)

// OutcomeKind classifies a task outcome.
type OutcomeKind string

const (
	OutcomeProposalCreated OutcomeKind = "proposal_created"
	OutcomePlanPrepared    OutcomeKind = "plan_prepared"
	OutcomeStateChanged    OutcomeKind = "state_changed"
	OutcomeIndexRebuilt    OutcomeKind = "index_rebuilt"
	OutcomeNoop            OutcomeKind = "noop"
)

// Outcome is what a task returns for one processed item.
type Outcome struct {
	Kind     OutcomeKind
	TargetID string
	Detail   string
}

// Env is the shared environment tasks receive.
type Env struct {
	Store         ports.CoreStorage
	Cursor        CursorStore
	Memories      *coreapp.MemoryService
	Consolidation *consolidationapp.Service
	PlanRepo      consolidationports.PlanRepository
	Dreaming      ProposalStore
	Embedder      ports.VectorEmbedder // optional
	Logger        *slog.Logger
	IndexRunner   IndexRunner   // optional; nil = IndexTask no-op
	Reinforcer    Reinforcer    // optional; nil = ReinforceTask no-op
	Evidence      EvidenceSource // optional; nil = ConflictTask passes no evidence records
}

// EvidenceSource builds the evidence.Record set for a group of Memories
// (e.g. from their SourceRefs). Used by ConflictTask.
type EvidenceSource interface {
	RecordsFor(ctx context.Context, memories []domain.Memory) ([]evidence.Record, error)
}

// IndexRunner checks derived-index drift and repairs it (sqlitecore/FTS adapter).
type IndexRunner interface {
	CheckAndRepair(ctx context.Context) (findings int, changed bool, err error)
}

// Reinforcer applies access_count → confidence reinforcement (low frequency).
type Reinforcer interface {
	Reinforce(ctx context.Context) (int, error)
}

// Task processes one Memory (new or updated since the cursor).
type Task interface {
	Name() string
	ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error)
}

// GlobalTask runs once per tick, not tied to one Memory.
type GlobalTask interface {
	Name() string
	Run(ctx context.Context, env Env) ([]Outcome, error)
}

// ProposalStore is the dream-proposal surface the worker tasks require.
// *dreaming.Store satisfies it (in-memory); a sqlite adapter provides a
// persistent review queue for the hippora-review CLI.
type ProposalStore interface {
	Propose(ctx context.Context, p dreaming.Proposal) error
	List(ctx context.Context, status dreaming.Status) ([]dreaming.Proposal, error)
	Transition(ctx context.Context, id string, to dreaming.Status, actor, note string) error
}

// CursorStore persists the worker scan cursor.
type CursorStore interface {
	GetWorkerCursor(ctx context.Context, name string) (string, error)
	SetWorkerCursor(ctx context.Context, name, value string) error
}

// TaskConfig selects which tasks are enabled.
type TaskConfig struct {
	Dedup         bool
	Conflict      bool
	Consolidation bool
	Lifecycle     bool
	Index         bool
	Reinforce     bool
	Decay         bool
	Expire        bool
}

// DefaultTaskConfig enables the low-risk tasks only (high-risk proposal tasks
// stay off until the operator opts in).
func DefaultTaskConfig() TaskConfig {
	return TaskConfig{Lifecycle: true, Index: true}
}
