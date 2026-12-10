package ports

import (
	"context"

	"hippora/internal/core/domain"
)

type MemoryRepository interface {
	Create(context.Context, domain.Memory) error
	Get(context.Context, domain.MemoryID) (domain.Memory, error)
	Update(context.Context, domain.Memory) error
}

type RelationRepository interface {
	Create(context.Context, domain.MemoryRelation) error
	ListFrom(context.Context, domain.MemoryID, int) ([]domain.MemoryRelation, error)
	ListTo(context.Context, domain.MemoryID, int) ([]domain.MemoryRelation, error)
}

type OperationRepository interface {
	Create(context.Context, domain.MemoryOperation) error
	GetByIdempotencyKey(context.Context, string) (domain.MemoryOperation, error)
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
