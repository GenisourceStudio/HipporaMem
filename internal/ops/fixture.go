// Package ops contains operational verification helpers for the Core runtime:
// migration replay/recovery, worker lease and retry modelling, concurrency
// stress harnesses, and sensitive-data policy checks.
//
// Everything in this package is verification-only. Helpers operate on caller
// supplied temporary paths and never open or mutate a production database.
package ops

import (
	"fmt"
	"time"

	"hippora/internal/core/domain"
)

// NewSeedMemory returns a valid Core memory together with the matching
// memory_created operation. Writing both inside one ports.Transaction keeps
// sqlitecore.AuditIntegrity's "memory_without_created_operation" check clean,
// which makes these records suitable as deterministic fixtures for recovery
// and stress verification.
func NewSeedMemory(id string) (domain.Memory, domain.MemoryOperation) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	memory := domain.Memory{
		ID:         domain.MemoryID(id),
		Type:       "fact",
		Content:    fmt.Sprintf("Hippora recovery stress fixture memory %s about cognitive systems", id),
		Scope:      domain.Scope{Type: domain.ScopeProject, ID: "ops-project"},
		Importance: 0.7,
		Confidence: 0.95,
		Status:     domain.MemoryActive,
		Tags:       []string{"ops"},
		Entities:   []string{"Hippora"},
		Metadata:   map[string]string{"kind": "fixture"},
		SourceRef:  "source://ops/" + id,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	operation := domain.MemoryOperation{
		ID:             domain.OperationID("op-" + id),
		Type:           domain.OperationMemoryCreated,
		TargetMemoryID: memory.ID,
		ResultObjectID: string(memory.ID),
		IdempotencyKey: "ops-create-" + id,
		Fingerprint:    "sha256:ops-fixture",
		Status:         domain.OperationApplied,
		Summary:        "seed memory for ops verification",
		CreatedAt:      now,
	}
	return memory, operation
}
