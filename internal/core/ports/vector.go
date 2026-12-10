// Package ports contains optional capabilities consumed by Core Application.
package ports

import (
	"context"

	"hippora/internal/core/domain"
)

// MemoryVectorIndexer maintains a rebuildable derived vector index. It is
// deliberately separate from canonical Memory persistence: failures must not
// roll back a committed Memory/Operation transaction, but callers can retry
// indexing using the same canonical Memory value.
type MemoryVectorIndexer interface {
	IndexMemory(context.Context, domain.Memory) error
	DeleteMemory(context.Context, domain.MemoryID) error
}
