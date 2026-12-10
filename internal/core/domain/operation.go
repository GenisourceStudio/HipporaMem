package domain

import (
	"errors"
	"fmt"
	"time"
)

type OperationID string

type OperationType string

const (
	OperationMemoryCreated OperationType = "memory_created"
	OperationMemoryUpdated OperationType = "memory_updated"
	OperationMemoryDeleted OperationType = "memory_deleted"
	OperationMemoryArchived OperationType = "memory_archived"
	OperationMemoryRestored OperationType = "memory_restored"
	OperationRelationCreated OperationType = "relation_created"
	OperationConsolidated OperationType = "consolidated"
)

type OperationStatus string

const (
	OperationApplied OperationStatus = "applied"
)

type MemoryOperation struct {
	ID OperationID
	Type OperationType
	TargetMemoryID MemoryID
	ResultObjectID string
	IdempotencyKey string
	Fingerprint string
	Status OperationStatus
	Summary string
	CreatedAt time.Time
}

func (o MemoryOperation) Validate() error {
	if o.ID == "" { return errors.New("operation ID is required") }
	switch o.Type {
	case OperationMemoryCreated, OperationMemoryUpdated, OperationMemoryDeleted,
		OperationMemoryArchived, OperationMemoryRestored, OperationRelationCreated, OperationConsolidated:
	default:
		return fmt.Errorf("unsupported operation type %q", o.Type)
	}
	if o.TargetMemoryID == "" { return errors.New("operation target memory ID is required") }
	if o.ResultObjectID == "" { return errors.New("operation result object ID is required") }
	if o.IdempotencyKey == "" { return errors.New("operation idempotency key is required") }
	if o.Fingerprint == "" { return errors.New("operation fingerprint is required") }
	if o.Status != OperationApplied { return fmt.Errorf("unsupported operation status %q", o.Status) }
	if o.Summary == "" { return errors.New("operation summary is required") }
	return nil
}
