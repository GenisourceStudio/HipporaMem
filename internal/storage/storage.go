// Package storage defines the minimal Storage Port interfaces that the
// Cognitive Core depends on. Concrete adapters (e.g. the SQLite adapter)
// implement these interfaces. The Core must never depend on a concrete
// database client (docs 06 §8, docs 10 §7).
//
// Round 1 intentionally defines only the repositories that Memory Foundation
// actually needs, avoiding speculative abstraction (docs 06 §8, docs 10 §2.3).
package storage

import (
	"context"
	"errors"
	"time"

	"hippora/internal/domain"
)

// MemoryRepository persists canonical memory records.
type MemoryRepository interface {
	Create(ctx context.Context, m *domain.Memory) error
	Get(ctx context.Context, id domain.ID) (*domain.Memory, error)
	Update(ctx context.Context, m *domain.Memory) error
	// Delete performs a logical delete: it transitions the memory to
	// StatusDeleted rather than physically removing the row (docs 08 §12).
	Delete(ctx context.Context, id domain.ID) error
	// Search retrieves memories matching a query + filter. The keyword route
	// uses the full-text index; scope and lifecycle filtering are applied
	// server-side (docs 07 §5, §6).
	Search(ctx context.Context, query string, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error)
	// UpdateStatus transitions a memory's lifecycle status (docs 08 §4).
	UpdateStatus(ctx context.Context, id domain.ID, status domain.LifecycleStatus) error
	// ListActive returns active (non-deleted, non-archived) memories matching
	// the scope, bounded by limit (used for candidate recall in dedup, docs 05 §8).
	ListActive(ctx context.Context, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error)
	// List returns memories matching the scope, ordered by updated_at desc,
	// bounded by limit. statuses, when non-empty, filters to those lifecycle
	// states; an empty list returns all non-deleted memories (used by the
	// inspector, docs PRD §5.8).
	List(ctx context.Context, filter domain.SearchFilter, statuses []domain.LifecycleStatus, limit int) ([]domain.SearchResult, error)
}

// MemoryVersionRepository persists immutable memory versions.
type MemoryVersionRepository interface {
	Create(ctx context.Context, v *domain.MemoryVersion) error
	Get(ctx context.Context, memoryID domain.ID, versionNo int) (*domain.MemoryVersion, error)
	// List returns all versions of a memory in ascending version order.
	List(ctx context.Context, memoryID domain.ID) ([]*domain.MemoryVersion, error)
}

// SourceRepository persists memory provenance sources.
type SourceRepository interface {
	Create(ctx context.Context, s *domain.Source) error
	Get(ctx context.Context, id domain.ID) (*domain.Source, error)
}

// EventRepository persists normalized agent events.
type EventRepository interface {
	Create(ctx context.Context, e *domain.Event) error
	Get(ctx context.Context, id domain.ID) (*domain.Event, error)
	// GetByIdempotencyKey returns the event already recorded for a key, or
	// ErrNotFound when no such event exists.
	GetByIdempotencyKey(ctx context.Context, key string, scope domain.EventScope) (*domain.Event, error)
	// UpdateStatus transitions an event's processing status.
	UpdateStatus(ctx context.Context, id domain.ID, status domain.ProcessingStatus) error
}

// ErrLeaseLost means a worker no longer owns the active lease for a job.
var ErrLeaseLost = errors.New("job lease lost")

// JobRepository persists background jobs.
type JobRepository interface {
	Create(ctx context.Context, j *domain.Job) error
	Get(ctx context.Context, id domain.ID) (*domain.Job, error)

	// Claim atomically dequeues the next available (pending or expired-lease)
	// job and marks it processing with a lease until `until`. Returns
	// ErrNotFound when no job is available.
	Claim(ctx context.Context, workerID string, until time.Time) (*domain.Job, error)

	// RenewLease extends a processing job's lease while it is still owned and
	// has not expired.
	RenewLease(ctx context.Context, id domain.ID, workerID string, until time.Time) error

	// Complete marks a job succeeded only when workerID still owns its lease.
	Complete(ctx context.Context, id domain.ID, workerID string) error

	// Fail releases an owned job for retry, or marks it terminal when exhausted.
	Fail(ctx context.Context, id domain.ID, workerID, errMsg string, retryAt time.Time, terminal bool) error
}

// EntityRepository persists knowledge entities (docs 06 §4.6).
type EntityRepository interface {
	Create(ctx context.Context, e *domain.Entity) error
	Get(ctx context.Context, id domain.ID) (*domain.Entity, error)
	// GetByNormalizedName finds an entity by its normalized name in scope.
	GetByNormalizedName(ctx context.Context, normalizedName string) (*domain.Entity, error)
	// List returns entities ordered by name, bounded by limit.
	List(ctx context.Context, limit int) ([]*domain.Entity, error)
}

// RelationRepository persists typed relations between knowledge objects
// (docs 06 §4.7, §4.8).
type RelationRepository interface {
	Create(ctx context.Context, r *domain.Relation) error
	// LinkMemoryEntity associates a memory with an entity (docs 06 §4.8).
	LinkMemoryEntity(ctx context.Context, memoryID, entityID domain.ID, role string) error
	// ListEntityMemories returns memory IDs linked to an entity (docs 07 §6.4).
	ListEntityMemories(ctx context.Context, entityID domain.ID, limit int) ([]domain.ID, error)
}

// PendingSummary is accumulated state for one scope awaiting distillation.
type PendingSummary struct {
	AgentID       string
	ProjectID     string
	Turns         []SummaryTurn
	Tokens        int
	LastMessageAt time.Time
}

// SummaryTurn is one dialogue turn queued for distillation.
type SummaryTurn struct {
	Speaker     string
	DiaID       string
	Text        string
	SessionDate string
}

// SummaryPendingRepository tracks turns accumulated per scope until the
// SoMem-style dual threshold (tokens or idle) fires (docs 18 §10).
type SummaryPendingRepository interface {
	// Append atomically adds one turn and its token estimate to a scope's batch.
	Append(ctx context.Context, agentID, projectID string, turn SummaryTurn, tokenDelta int, at time.Time) error
	// TakeReady atomically removes and returns threshold-crossed batches. Call
	// inside a storage transaction together with creation of summary jobs.
	TakeReady(ctx context.Context, now time.Time, tokenThreshold int, idleAfter time.Duration) ([]*PendingSummary, error)

	Upsert(ctx context.Context, p *PendingSummary) error
	List(ctx context.Context) ([]*PendingSummary, error)
	Delete(ctx context.Context, agentID, projectID string) error
}

// SummaryRepository persists distilled facts and their FTS index (docs 18 §10).
type SummaryRepository interface {
	Create(ctx context.Context, s *domain.Summary) error
	// Search returns summaries matching query via FTS, scoped to agent/project.
	Search(ctx context.Context, query, agentID, projectID string, limit int) ([]*domain.Summary, error)
	// List returns all summaries, optionally scoped (empty agentID/projectID = all).
	List(ctx context.Context, agentID, projectID string) ([]*domain.Summary, error)
}

// TransactionManager runs fn inside a single transaction. All repository
// writes performed through the same Store within fn are committed atomically
// (docs 06 §7.1).
type TransactionManager interface {
	InTx(ctx context.Context, fn func(tx Tx) error) error
}

// Tx is the transactional handle handed to TransactionManager.InTx callbacks.
// It is an opaque marker in the Port; the adapter exposes its concrete type.
type Tx interface {
	// Context returns the transaction's context.
	Context() context.Context
	// Repositories returned by Tx are bound to the active transaction.
	Memories() MemoryRepository
	Versions() MemoryVersionRepository
	Sources() SourceRepository
	Events() EventRepository
	Jobs() JobRepository
	SummaryPending() SummaryPendingRepository
}

// ErrNotFound is returned by repositories when a requested record does not
// exist.
type ErrNotFound struct {
	Resource string
}

func (e *ErrNotFound) Error() string {
	return e.Resource + ": not found"
}

// Store is the aggregate entry point that adapters implement. It exposes each
// repository plus the transaction manager in a single unit so the Core can
// coordinate multi-repository writes.
type Store interface {
	Memories() MemoryRepository
	Versions() MemoryVersionRepository
	Sources() SourceRepository
	Events() EventRepository
	Jobs() JobRepository
	Entities() EntityRepository
	Relations() RelationRepository
	Summaries() SummaryRepository
	SummaryPending() SummaryPendingRepository
	Transactions() TransactionManager

	// BackupTo writes a consistent snapshot of the store to the given path
	// (docs 11 §14). For SQLite this is a VACUUM INTO (safe under WAL).
	BackupTo(ctx context.Context, dest string) error

	// Close releases underlying resources (e.g. the database handle).
	Close() error
}
