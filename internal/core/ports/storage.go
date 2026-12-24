package ports

import (
	"context"
	"errors"

	"hippora/internal/core/domain"
)

var (
	ErrNotFound = errors.New("core resource not found")
	ErrIdempotencyConflict = errors.New("idempotency key already belongs to a different operation")
)

// Repository methods use resource-specific names so the interfaces can be
// composed into CoreStorage and Transaction without Go method-name collisions.
type MemoryRepository interface {
	CreateMemory(context.Context, domain.Memory) error
	GetMemory(context.Context, domain.MemoryID) (domain.Memory, error)
	UpdateMemory(context.Context, domain.Memory) error
	SearchMemories(context.Context, domain.MemorySearchRequest) ([]domain.Memory, error)
	ListMemoriesForVectorIndex(context.Context, domain.MemoryID, int) ([]domain.Memory, error)
}

type RelationRepository interface {
	CreateRelation(context.Context, domain.MemoryRelation) error
	GetRelation(context.Context, domain.RelationID) (domain.MemoryRelation, error)
	ListRelationsFrom(context.Context, domain.MemoryID, int) ([]domain.MemoryRelation, error)
	ListRelationsTo(context.Context, domain.MemoryID, int) ([]domain.MemoryRelation, error)
}

type OperationRepository interface {
	AppendOperation(context.Context, domain.MemoryOperation) error
	FindOperationByIdempotencyKey(context.Context, string) (domain.MemoryOperation, error)
}

type MigrationRunner interface {
	Migrate(context.Context) error
}

type UnitOfWork interface {
	WithinTransaction(context.Context, func(Transaction) error) error
}

type Transaction interface {
	Memories() MemoryRepository
	Relations() RelationRepository
	Operations() OperationRepository
}

type CoreStorage interface {
	MemoryRepository
	RelationRepository
	OperationRepository
	UnitOfWork
	MigrationRunner
	Close() error
}
