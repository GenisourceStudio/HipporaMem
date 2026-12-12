package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type RelationService struct {
	store ports.CoreStorage
	newID IDGenerator
	now func() time.Time
}

type CreateRelationInput struct {
	From domain.MemoryID
	To domain.MemoryID
	Type domain.RelationType
	Weight float64
	Metadata map[string]string
	IdempotencyKey string
}

type RelationResult struct {
	Relation domain.MemoryRelation
	Duplicate bool
}

func NewRelationService(store ports.CoreStorage, newID IDGenerator) *RelationService {
	if newID == nil { newID = randomID }
	return &RelationService{store: store, newID: newID, now: time.Now}
}

func (s *RelationService) Create(ctx context.Context, input CreateRelationInput) (RelationResult, error) {
	if s == nil || s.store == nil { return RelationResult{}, errors.New("Core storage is not configured") }
	if s.newID == nil { return RelationResult{}, errors.New("Core ID generator is not configured") }
	if s.now == nil { return RelationResult{}, errors.New("Core clock is not configured") }
	if input.IdempotencyKey == "" { return RelationResult{}, errors.New("idempotency key is required") }
	fromID, toID, err := domain.NormalizeRelationEndpoints(input.Type, input.From, input.To)
	if err != nil { return RelationResult{}, fmt.Errorf("normalize relation endpoints: %w", err) }
	input.From, input.To = fromID, toID
	fingerprint, err := requestFingerprint(struct {
		From domain.MemoryID
		To domain.MemoryID
		Type domain.RelationType
		Weight float64
		Metadata map[string]string
	}{input.From, input.To, input.Type, input.Weight, input.Metadata})
	if err != nil { return RelationResult{}, err }

	var result RelationResult
	err = s.store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		existing, err := tx.Operations().FindOperationByIdempotencyKey(ctx, input.IdempotencyKey)
		if err == nil {
			if existing.Type != domain.OperationRelationCreated || existing.Fingerprint != fingerprint {
				return ports.ErrIdempotencyConflict
			}
			if existing.ResultObjectID == "" { return errors.New("idempotent relation operation has no result object ID") }
			relation, err := tx.Relations().GetRelation(ctx, domain.RelationID(existing.ResultObjectID))
			if err != nil { return fmt.Errorf("load relation from idempotent operation: %w", err) }
			result = RelationResult{Relation: relation, Duplicate: true}
			return nil
		}
		if !errors.Is(err, ports.ErrNotFound) { return err }

		from, err := tx.Memories().GetMemory(ctx, input.From)
		if err != nil { return fmt.Errorf("load relation source memory: %w", err) }
		to, err := tx.Memories().GetMemory(ctx, input.To)
		if err != nil { return fmt.Errorf("load relation target memory: %w", err) }
		if from.Status == domain.MemoryDeleted || to.Status == domain.MemoryDeleted {
			return ports.ErrNotFound
		}

		relationID, err := s.newID()
		if err != nil { return err }
		if relationID == "" { return errors.New("ID generator returned an empty ID") }
		relation := domain.MemoryRelation{
			ID: domain.RelationID(relationID), From: input.From, To: input.To,
			Type: input.Type, Weight: input.Weight, Metadata: input.Metadata, CreatedAt: s.now().UTC(),
		}
		if err := relation.Validate(); err != nil { return fmt.Errorf("validate relation: %w", err) }
		if err := tx.Relations().CreateRelation(ctx, relation); err != nil { return err }

		operationID, err := s.newID()
		if err != nil { return err }
		if operationID == "" { return errors.New("ID generator returned an empty operation ID") }
		operation := domain.MemoryOperation{
			ID: domain.OperationID(operationID), Type: domain.OperationRelationCreated,
			TargetMemoryID: input.From, ResultObjectID: string(relation.ID),
			IdempotencyKey: input.IdempotencyKey, Fingerprint: fingerprint,
			Status: domain.OperationApplied, Summary: "created memory relation", CreatedAt: s.now().UTC(),
		}
		if err := tx.Operations().AppendOperation(ctx, operation); err != nil { return err }
		result = RelationResult{Relation: relation}
		return nil
	})
	if err != nil { return RelationResult{}, err }
	return result, nil
}
