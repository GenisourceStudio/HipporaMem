package sqlitecore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type operationRepository struct { q sqlExecutor }

func (r *operationRepository) AppendOperation(ctx context.Context, operation domain.MemoryOperation) error {
	if err := operation.Validate(); err != nil { return fmt.Errorf("validate memory operation: %w", err) }
	created := operation.CreatedAt
	if created.IsZero() { created = time.Now().UTC() }
	_, err := r.q.ExecContext(ctx, `INSERT INTO memory_operations(
		id, operation_type, target_memory_id, result_object_id, idempotency_key,
		fingerprint, status, summary, created_at, plan_id, result_status
	) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		string(operation.ID), string(operation.Type), string(operation.TargetMemoryID), operation.ResultObjectID,
		operation.IdempotencyKey, operation.Fingerprint, string(operation.Status), operation.Summary,
		formatTime(created), operation.PlanID, string(operation.ResultStatus))
	if err == nil { return nil }

	existing, lookupErr := r.FindOperationByIdempotencyKey(ctx, operation.IdempotencyKey)
	if lookupErr != nil {
		if errors.Is(lookupErr, ports.ErrNotFound) { return fmt.Errorf("insert memory operation: %w", err) }
		return fmt.Errorf("resolve operation idempotency conflict: %w", lookupErr)
	}
	if existing.Type == operation.Type && existing.TargetMemoryID == operation.TargetMemoryID &&
		existing.ResultObjectID == operation.ResultObjectID && existing.Status == operation.Status &&
		existing.Fingerprint == operation.Fingerprint && existing.PlanID == operation.PlanID &&
		existing.ResultStatus == operation.ResultStatus && existing.Summary == operation.Summary {
		return nil
	}
	return ports.ErrIdempotencyConflict
}

func (r *operationRepository) FindOperationByIdempotencyKey(ctx context.Context, key string) (domain.MemoryOperation, error) {
	var operation domain.MemoryOperation
	var id, operationType, targetID, status, createdAt, resultStatus string
	err := r.q.QueryRowContext(ctx, `SELECT id, operation_type, target_memory_id, result_object_id,
		idempotency_key, fingerprint, status, summary, created_at, plan_id, result_status
		FROM memory_operations WHERE idempotency_key=?`, key).Scan(
		&id, &operationType, &targetID, &operation.ResultObjectID, &operation.IdempotencyKey,
		&operation.Fingerprint, &status, &operation.Summary, &createdAt, &operation.PlanID, &resultStatus)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) { return domain.MemoryOperation{}, notFound("memory operation") }
		return domain.MemoryOperation{}, fmt.Errorf("find memory operation: %w", err)
	}
	operation.ID = domain.OperationID(id)
	operation.Type = domain.OperationType(operationType)
	operation.TargetMemoryID = domain.MemoryID(targetID)
	operation.Status = domain.OperationStatus(status)
	operation.ResultStatus = domain.ConsolidationResultStatus(resultStatus)
	operation.CreatedAt, err = time.Parse(timestampLayout, createdAt)
	if err != nil { return domain.MemoryOperation{}, fmt.Errorf("parse operation created_at: %w", err) }
	return operation, nil
}

var _ ports.OperationRepository = (*operationRepository)(nil)
