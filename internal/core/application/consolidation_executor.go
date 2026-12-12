package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

var (
	ErrStaleConsolidationPlan = ports.ErrStaleConsolidationPlan
	ErrConsolidationTargetUnavailable = ports.ErrConsolidationTargetUnavailable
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
	replayed := false
	err := e.store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		// Idempotency must be resolved before checking snapshots: a successful
		// replay remains valid even though its own first execution changed them.
		existing, err := tx.Operations().FindOperationByIdempotencyKey(ctx, request.IdempotencyKey)
		if err == nil {
			if existing.Type != domain.OperationConsolidated || existing.Fingerprint != request.Fingerprint ||
				existing.PlanID != request.PlanID {
				return ports.ErrIdempotencyConflict
			}
			result = domain.ConsolidationResult{
				PlanID: existing.PlanID, Fingerprint: existing.Fingerprint,
				Status: existing.ResultStatus, AppliedAt: existing.CreatedAt,
			}
			if existing.ResultStatus == domain.ConsolidationApplied {
				result.ResultMemoryID = domain.MemoryID(existing.ResultObjectID)
			} else if existing.ResultStatus == domain.ConsolidationNeedsReview {
				result.Reason = existing.Summary
			}
			if err := result.Validate(); err != nil { return fmt.Errorf("validate replayed consolidation result: %w", err) }
			replayed = true
			if result.Status == domain.ConsolidationApplied {
				// Rebuild the complete derived view for all touched memories.
				ids := make(map[domain.MemoryID]struct{}, len(request.Targets)+1)
				ids[result.ResultMemoryID] = struct{}{}
				for _, target := range request.Targets { ids[target.MemoryID] = struct{}{} }
				for id := range ids {
					memory, getErr := tx.Memories().GetMemory(ctx, id)
					if getErr != nil { return fmt.Errorf("load memory for consolidation replay repair: %w", getErr) }
					changed = append(changed, memory)
				}
			}
			return nil
		}
		if !errors.Is(err, ports.ErrNotFound) { return err }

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
			relationMergeRepo, ok := tx.Relations().(ports.MemoryMergeRelationRepository)
			if !ok { return errors.New("Core relation repository does not support atomic Memory merge rewiring") }
			mergeIDs := sortedTargetIDs(targets)
			relations, err := relationMergeRepo.ListRelationsForMemories(ctx, mergeIDs)
			if err != nil { return err }
			rewiredRelations, conflictReason := planMergedRelations(relations, mergeIDs, request.SurvivorID)
			if conflictReason != "" {
				result.Status = domain.ConsolidationNeedsReview
				result.Reason = "merge requires review: " + conflictReason
				result.AppliedAt = now
				break
			}

			survivor := targets[request.SurvivorID]
			sourceGroups := make([][]string, 0, len(mergeIDs)+2)
			sourceGroups = append(sourceGroups, survivor.CanonicalSourceRefs())
			for _, id := range mergeIDs { sourceGroups = append(sourceGroups, targets[id].CanonicalSourceRefs()) }
			sourceGroups = append(sourceGroups, request.Proposed.SourceRefs)
			survivor.SourceRefs = mergeSourceRefs(sourceGroups...)
			if survivor.SourceRef == "" && len(survivor.SourceRefs) > 0 { survivor.SourceRef = survivor.SourceRefs[0] }
			applyCandidate(&survivor, *request.Proposed)
			survivor.UpdatedAt = now
			if err := survivor.Validate(); err != nil { return err }

			if err := relationMergeRepo.DeleteRelationsForMemories(ctx, mergeIDs); err != nil { return err }
			for _, relation := range rewiredRelations {
				if err := tx.Relations().CreateRelation(ctx, relation); err != nil { return fmt.Errorf("create rewired Memory relation %s: %w", relation.ID, err) }
			}
			if err := tx.Memories().UpdateMemory(ctx, survivor); err != nil { return err }
			changed = append(changed, survivor)
			for _, id := range mergeIDs {
				if id == request.SurvivorID { continue }
				memory := targets[id]
				memory.Status = domain.MemoryArchived
				memory.DeletedAt = nil
				memory.UpdatedAt = now
				if err := memory.Validate(); err != nil { return err }
				if err := tx.Memories().UpdateMemory(ctx, memory); err != nil { return err }
				changed = append(changed, memory)
			}
			result.Status, result.ResultMemoryID, result.AppliedAt = domain.ConsolidationApplied, survivor.ID, now
		case domain.ConsolidationNoop:
			result.Status, result.AppliedAt = domain.ConsolidationNoChange, now
		case domain.ConsolidationConflict:
			result.Status, result.AppliedAt = domain.ConsolidationNeedsReview, now
			result.Reason = "consolidation requires review: planner identified an unresolved conflict"
		}

		targetID := result.ResultMemoryID
		resultObjectID := string(result.ResultMemoryID)
		if result.Status != domain.ConsolidationApplied {
			targetID = ""
			resultObjectID = "consolidation:none"
		}
		opID, err := e.nextID(); if err != nil { return err }
		op := domain.MemoryOperation{
			ID: domain.OperationID(opID), Type: domain.OperationConsolidated,
			TargetMemoryID: targetID, ResultObjectID: resultObjectID,
			IdempotencyKey: request.IdempotencyKey, Fingerprint: request.Fingerprint,
			PlanID: request.PlanID, ResultStatus: result.Status,
			Status: domain.OperationApplied, Summary: consolidationOperationSummary(request, result),
			CreatedAt: now,
		}
		return tx.Operations().AppendOperation(ctx, op)
	})
	if err != nil { return domain.ConsolidationResult{}, err }
	if err := result.Validate(); err != nil { return domain.ConsolidationResult{}, err }

	// A replay intentionally runs the same derived-index synchronization as
	// the first execution, allowing callers to repair a failed post-commit sync.
	if e.vectorIndexer != nil {
		for _, memory := range changed {
			var err error
			if memory.Status == domain.MemoryDeleted || memory.Status == domain.MemoryArchived {
				err = e.vectorIndexer.DeleteMemory(ctx, memory.ID)
			} else {
				err = e.vectorIndexer.IndexMemory(ctx, memory)
			}
			if err != nil {
				prefix := "canonical consolidation committed"
				if replayed { prefix = "canonical consolidation was previously committed" }
				return result, fmt.Errorf("%s but vector synchronization failed for %s; replay index repair: %w", prefix, memory.ID, err)
			}
		}
	}
	return result, nil
}

func (e *ConsolidationExecutor) newMemory(scope domain.Scope, candidate domain.MemoryCandidate, now time.Time) (domain.Memory, error) {
	id, err := e.nextID(); if err != nil { return domain.Memory{}, err }
	memory := domain.Memory{ID: domain.MemoryID(id), Type: candidate.Type, Content: candidate.Content,
		Scope: scope, Importance: candidate.Importance, Confidence: candidate.Confidence,
		Status: domain.MemoryActive, Tags: candidate.Tags, Entities: candidate.Entities,
		Metadata: candidate.Metadata, SourceRefs: mergeSourceRefs(candidate.SourceRefs), CreatedAt: now, UpdatedAt: now}
	if memory.SourceRef == "" && len(memory.SourceRefs) > 0 { memory.SourceRef = memory.SourceRefs[0] }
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
	memory.SourceRefs = mergeSourceRefs(memory.CanonicalSourceRefs(), candidate.SourceRefs)
	if memory.SourceRef == "" && len(memory.SourceRefs) > 0 { memory.SourceRef = memory.SourceRefs[0] }
}


type mergedRelationKey struct {
	from domain.MemoryID
	to domain.MemoryID
	typeName domain.RelationType
}

func sortedTargetIDs(targets map[domain.MemoryID]domain.Memory) []domain.MemoryID {
	ids := make([]domain.MemoryID, 0, len(targets))
	for id := range targets { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// planMergedRelations computes a complete graph rewrite before any canonical
// mutation. Internal edges disappear; compatible duplicate edges are collapsed.
func planMergedRelations(relations []domain.MemoryRelation, mergedIDs []domain.MemoryID, survivorID domain.MemoryID) ([]domain.MemoryRelation, string) {
	merged := make(map[domain.MemoryID]struct{}, len(mergedIDs))
	for _, id := range mergedIDs { merged[id] = struct{}{} }
	ordered := append([]domain.MemoryRelation(nil), relations...)
	sort.Slice(ordered, func(i, j int) bool {
		if !ordered[i].CreatedAt.Equal(ordered[j].CreatedAt) { return ordered[i].CreatedAt.Before(ordered[j].CreatedAt) }
		return ordered[i].ID < ordered[j].ID
	})
	byKey := make(map[mergedRelationKey]domain.MemoryRelation)
	for _, original := range ordered {
		relation := original
		if _, ok := merged[relation.From]; ok { relation.From = survivorID }
		if _, ok := merged[relation.To]; ok { relation.To = survivorID }
		if relation.From == relation.To { continue }
		canonical, err := relation.Canonicalized()
		if err != nil { return nil, fmt.Sprintf("relation %s cannot be normalized after endpoint rewiring: %v", relation.ID, err) }
		relation = canonical
		if err := relation.Validate(); err != nil { return nil, fmt.Sprintf("relation %s is invalid after endpoint rewiring: %v", relation.ID, err) }
		key := mergedRelationKey{from: relation.From, to: relation.To, typeName: relation.Type}
		existing, found := byKey[key]
		if !found { byKey[key] = relation; continue }
		if existing.Weight != relation.Weight {
			return nil, fmt.Sprintf("relations %s and %s collapse to %s -> %s (%s) with different weights", existing.ID, relation.ID, relation.From, relation.To, relation.Type)
		}
		metadata, conflictKey, conflict := mergeRelationMetadata(existing.Metadata, relation.Metadata)
		if conflict {
			return nil, fmt.Sprintf("relations %s and %s collapse to %s -> %s (%s) with conflicting metadata key %q", existing.ID, relation.ID, relation.From, relation.To, relation.Type, conflictKey)
		}
		existing.Metadata = metadata
		byKey[key] = existing
	}
	keys := make([]mergedRelationKey, 0, len(byKey))
	for key := range byKey { keys = append(keys, key) }
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].from != keys[j].from { return keys[i].from < keys[j].from }
		if keys[i].to != keys[j].to { return keys[i].to < keys[j].to }
		return keys[i].typeName < keys[j].typeName
	})
	out := make([]domain.MemoryRelation, 0, len(keys))
	for _, key := range keys { out = append(out, byKey[key]) }
	return out, ""
}

func mergeRelationMetadata(left, right map[string]string) (map[string]string, string, bool) {
	merged := make(map[string]string, len(left)+len(right))
	for key, value := range left { merged[key] = value }
	for key, value := range right {
		if existing, ok := merged[key]; ok && existing != value { return nil, key, true }
		merged[key] = value
	}
	return merged, "", false
}

func mergeSourceRefs(groups ...[]string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, group := range groups {
		for _, source := range group {
			if source == "" { continue }
			if _, exists := seen[source]; exists { continue }
			seen[source] = struct{}{}
			out = append(out, source)
		}
	}
	return out
}

func consolidationOperationSummary(request domain.ConsolidationRequest, result domain.ConsolidationResult) string {
	if result.Reason != "" { return result.Reason }
	return "consolidation " + string(request.Action)
}
