package ports

import (
	"context"

	"hippora/internal/core/domain"
)

// Repository methods use resource-specific names so the interfaces can be
// composed into CoreStorage and Transaction without Go method-name collisions.
type MemoryRepository interface {
	CreateMemory(context.Context, domain.Memory) error
	GetMemory(context.Context, domain.MemoryID) (domain.Memory, error)
	UpdateMemory(context.Context, domain.Memory) error
}

type RelationRepository interface {
	CreateRelation(context.Context, domain.MemoryRelation) error
	ListRelationsFrom(context.Context, domain.MemoryID, int) ([]domain.MemoryRelation, error)
	ListRelationsTo(context.Context, domain.MemoryID, int) ([]domain.MemoryRelation, error)
}

type OperationRepository interface {
	AppendOperation(context.Context, domain.MemoryOperation) error
	FindOperationByIdempotencyKey(context.Context, string) (domain.MemoryOperation, error)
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
	Close() error
}
