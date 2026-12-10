package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

var (
	ErrStaleConsolidationPlan = errors.New("stale consolidation plan")
	ErrConsolidationTargetUnavailable = errors.New("consolidation target unavailable")
)

type ConsolidationExecutor struct {
	store ports.CoreStorage
	newID IDGenerator
	now func() time.Time
	vectorIndexer ports.MemoryVectorIndexer
}

func NewConsolidationExecutor(store ports.CoreStorage, newID IDGenerator, vectorIndexers ...ports.MemoryVectorIndexer) *ConsolidationExecutor {
	if newID == nil { newID = randomID }
	executor := &ConsolidationExecutor{store: store, newID: newID, now: time.Now}
	if len(vectorIndexers) > 0 { executor.vectorIndexer = vectorIndexers[0] }
	return executor
}

func (e *ConsolidationExecutor) ExecuteConsolidation(ctx context.Context, request domain.ConsolidationRequest) (domain.ConsolidationResult, error) {
	if e == nil || e.store == nil { return domain.ConsolidationResult{}, errors.New("Core storage is not configured") }
	if e.newID == nil || e.now == nil { return domain.ConsolidationResult{}, errors.New("Core ID generator or clock is not configured") }
	if err := request.Validate(); err != nil { return domain.ConsolidationResult{}, err }

	result := domain.ConsolidationResult{PlanID: request.PlanID, Fingerprint: request.Fingerprint}
	var changed []domain.Memory
	err := e.store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		// Re-read and pin every target before performing the first write.
		targets := make(map[domain.MemoryID]domain.Memory, len(request.Targets))
		for _, snapshot := range request.Targets {
			memory, err := tx.Memories().GetMemory(ctx, snapshot.MemoryID)
			if err != nil { return fmt.Errorf("%w: %s: %v", ErrConsolidationTargetUnavailable, snapshot.MemoryID, err) }
			if memory.Scope != request.Scope { return fmt.Errorf("%w: target %s changed scope", ErrStaleConsolidationPlan, snapshot.MemoryID) }
			if memory.Status == domain.MemoryDeleted || memory.Status == domain.MemoryArchived {
				return fmt.Errorf("%w: target %s is %s", ErrConsolidationTargetUnavailable, snapshot.MemoryID, memory.Status)
			}
			if memory.UpdatedAt.UTC().Format(time.RFC3339Nano) != snapshot.ExpectedUpdatedAt.UTC().Format(time.RFC3339Nano) {
				return fmt.Errorf("%w: target %s revision changed", ErrStaleConsolidationPlan, snapshot.MemoryID)
			}
			targets[memory.ID] = memory
		}

		now := e.now().UTC()
		switch request.Action {
		case domain.ConsolidationCreate, domain.ConsolidationRelate:
			memory, err := e.newMemory(request.Scope, request.Candidate, now)
			if err != nil { return err }
			if err := tx.Memories().CreateMemory(ctx, memory); err != nil { return err }
			changed = append(changed, memory)
			result.Status, result.ResultMemoryID, result.AppliedAt = domain.ConsolidationApplied, memory.ID, now
			if request.Action == domain.ConsolidationRelate {
				for _, spec := range request.Relations {
					id, err := e.nextID(); if err != nil { return err }
					relation := domain.MemoryRelation{ID: domain.RelationID(id), From: memory.ID, To: spec.TargetID, Type: spec.Type, Weight: spec.Weight, CreatedAt: now}
					if err := relation.Validate(); err != nil { return err }
					if err := tx.Relations().CreateRelation(ctx, relation); err != nil { return err }
				}
			}
		case domain.ConsolidationUpdate:
			memory := targets[request.Targets[0].MemoryID]
			applyCandidate(&memory, *request.Proposed)
			memory.UpdatedAt = now
			if err := memory.Validate(); err != nil { return err }
			if err := tx.Memories().UpdateMemory(ctx, memory); err != nil { return err }
			changed = append(changed, memory)
			result.Status, result.ResultMemoryID, result.AppliedAt = domain.ConsolidationApplied, memory.ID, now
		case domain.ConsolidationMerge:
			survivor := targets[request.SurvivorID]
			applyCandidate(&survivor, *request.Proposed)
			survivor.UpdatedAt = now
			if err := survivor.Validate(); err != nil { return err }
			if err := tx.Memories().UpdateMemory(ctx, survivor); err != nil { return err }
			changed = append(changed, survivor)
			for id, memory := range targets {
				if id == request.SurvivorID { continue }
				memory.Status = domain.MemoryArchived
				memory.DeletedAt = nil
				memory.UpdatedAt = now
				if err := memory.Validate(); err != nil { return err }
				if err := tx.Memories().UpdateMemory(ctx, memory); err != nil { return err }
				changed = append(changed, memory)
			}
			result.Status, result.ResultMemoryID, result.AppliedAt = domain.ConsolidationApplied, survivor.ID, now
		case domain.ConsolidationNoop:
			result.Status = domain.ConsolidationNoChange
		case domain.ConsolidationConflict:
			result.Status = domain.ConsolidationNeedsReview
		}

		// Keep the ledger write in the same transaction as canonical mutations.
		targetID := result.ResultMemoryID
		if targetID == "" && len(request.Targets) > 0 { targetID = request.Targets[0].MemoryID }
		if targetID == "" { return nil } // A pure NOOP has no canonical target to attach to the legacy ledger schema.
		opID, err := e.nextID(); if err != nil { return err }
		op := domain.MemoryOperation{
			ID: domain.OperationID(opID), Type: domain.OperationConsolidated,
			TargetMemoryID: targetID, ResultObjectID: string(targetID),
			IdempotencyKey: request.IdempotencyKey, Fingerprint: request.Fingerprint,
			Status: domain.OperationApplied, Summary: "applied consolidation " + string(request.Action), CreatedAt: now,
		}
		return tx.Operations().AppendOperation(ctx, op)
	})
	if err != nil { return domain.ConsolidationResult{}, err }
	if err := result.Validate(); err != nil { return domain.ConsolidationResult{}, err }

	// Vector state is derived: synchronize only after canonical commit.
	if e.vectorIndexer != nil {
		for _, memory := range changed {
			var err error
			if memory.Status == domain.MemoryDeleted { err = e.vectorIndexer.DeleteMemory(ctx, memory.ID) } else { err = e.vectorIndexer.IndexMemory(ctx, memory) }
			if err != nil { return result, fmt.Errorf("canonical consolidation committed but vector synchronization failed for %s; replay index repair: %w", memory.ID, err) }
		}
	}
	return result, nil
}

func (e *ConsolidationExecutor) newMemory(scope domain.Scope, candidate domain.MemoryCandidate, now time.Time) (domain.Memory, error) {
	id, err := e.nextID(); if err != nil { return domain.Memory{}, err }
	memory := domain.Memory{ID: domain.MemoryID(id), Type: candidate.Type, Content: candidate.Content,
		Scope: scope, Importance: candidate.Importance, Confidence: candidate.Confidence,
		Status: domain.MemoryActive, Tags: candidate.Tags, Entities: candidate.Entities,
		Metadata: candidate.Metadata, CreatedAt: now, UpdatedAt: now}
	if err := memory.Validate(); err != nil { return domain.Memory{}, err }
	return memory, nil
}

func (e *ConsolidationExecutor) nextID() (string, error) {
	id, err := e.newID()
	if err != nil { return "", err }
	if id == "" { return "", errors.New("ID generator returned an empty ID") }
	return id, nil
}

var _ ports.ConsolidationExecutor = (*ConsolidationExecutor)(nil)

func applyCandidate(memory *domain.Memory, candidate domain.MemoryCandidate) {
	memory.Type, memory.Content = candidate.Type, candidate.Content
	memory.Importance, memory.Confidence = candidate.Importance, candidate.Confidence
	memory.Tags, memory.Entities, memory.Metadata = candidate.Tags, candidate.Entities, candidate.Metadata
}
