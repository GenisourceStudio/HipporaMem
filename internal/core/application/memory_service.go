// Package application contains domain-independent Core use cases.
package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type IDGenerator func() (string, error)

type MemoryService struct {
	store ports.CoreStorage
	newID IDGenerator
	now func() time.Time
	vectorIndexer ports.MemoryVectorIndexer
	relationBuilder *RelationBuilder
}

// WithRelationBuilder wires the automatic edge builder (Background Worker
// design): after a Memory is created, weak edges (derived_from / related_to)
// are built automatically. Nil = disabled.
func (s *MemoryService) WithRelationBuilder(b *RelationBuilder) *MemoryService {
	if s != nil { s.relationBuilder = b }
	return s
}

type MemoryResult struct {
	Memory domain.Memory
	Duplicate bool
}

type CreateMemoryInput struct {
	Type string
	Content string
	Scope domain.Scope
	Importance float64
	Confidence float64
	Tags []string
	Entities []string
	Metadata map[string]string
	SourceRef string
	// SourceRecordID optionally links the Memory to a stored RawRecord
	// (dual-layer storage). Empty for callers that pass source refs only.
	SourceRecordID string
	// ValidFrom/ValidUntil are the optional factual validity window (valid
	// time) that RetrievalInput.AsOf filters against. Nil = open-ended.
	ValidFrom *time.Time
	ValidUntil *time.Time
	IdempotencyKey string
}

type UpdateMemoryInput struct {
	Content *string
	Type *string
	Importance *float64
	Confidence *float64
	Tags *[]string
	Entities *[]string
	Metadata *map[string]string
	SourceRef *string
	IdempotencyKey string
}

func NewMemoryService(store ports.CoreStorage, newID IDGenerator, vectorIndexers ...ports.MemoryVectorIndexer) *MemoryService {
	if newID == nil { newID = randomID }
	service:=&MemoryService{store: store, newID: newID, now: time.Now}
	if len(vectorIndexers)>0 { service.vectorIndexer=vectorIndexers[0] }
	return service
}

func randomID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate Core ID: %w", err) }
	return hex.EncodeToString(raw[:]), nil
}

func (s *MemoryService) Create(ctx context.Context, input CreateMemoryInput) (MemoryResult, error) {
	if err := s.ready(input.IdempotencyKey); err != nil { return MemoryResult{}, err }
	fingerprint, err := requestFingerprint(struct {
		Type string
		Content string
		Scope domain.Scope
		Importance float64
		Confidence float64
		Tags []string
		Entities []string
		Metadata map[string]string
		SourceRef string
		SourceRecordID string
		ValidFrom *time.Time
		ValidUntil *time.Time
	}{input.Type, input.Content, input.Scope, input.Importance, input.Confidence, input.Tags, input.Entities, input.Metadata, input.SourceRef, input.SourceRecordID, input.ValidFrom, input.ValidUntil})
	if err != nil { return MemoryResult{}, err }

	var result MemoryResult
	err = s.store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		replayed, duplicate, err := replayedMemory(ctx, tx, input.IdempotencyKey, domain.OperationMemoryCreated, fingerprint)
		if err != nil { return err }
		if duplicate {
			result = MemoryResult{Memory: replayed, Duplicate: true}
			return nil
		}

		id, err := s.nextID()
		if err != nil { return err }
		now := s.now().UTC()
		memory := domain.Memory{
			ID: domain.MemoryID(id), Type: input.Type, Content: input.Content,
			Scope: input.Scope, Importance: input.Importance, Confidence: input.Confidence,
			Status: domain.MemoryActive, Tags: input.Tags, Entities: input.Entities,
			Metadata: input.Metadata, SourceRef: input.SourceRef, SourceRecordID: input.SourceRecordID,
			ValidFrom: input.ValidFrom, ValidUntil: input.ValidUntil,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := memory.Validate(); err != nil { return fmt.Errorf("validate new memory: %w", err) }
		if err := tx.Memories().CreateMemory(ctx, memory); err != nil { return err }
		if err := s.appendOperation(ctx, tx, domain.OperationMemoryCreated, memory.ID, input.IdempotencyKey, fingerprint, "created memory"); err != nil {
			return err
		}
		result = MemoryResult{Memory: memory}
		return nil
	})
	if err != nil { return MemoryResult{}, err }
	if err:=s.syncVectorIndex(ctx,result.Memory);err!=nil { return result,err }
	if s.relationBuilder != nil && !result.Duplicate {
		if _, err := s.relationBuilder.BuildFor(ctx, result.Memory); err != nil { return result, err }
	}
	return result, nil
}

func (s *MemoryService) Get(ctx context.Context, id domain.MemoryID) (domain.Memory, error) {
	if err := s.checkStore(); err != nil { return domain.Memory{}, err }
	memory, err := s.store.GetMemory(ctx, id)
	if err != nil { return domain.Memory{}, err }
	if memory.Status == domain.MemoryDeleted { return domain.Memory{}, ports.ErrNotFound }
	return memory, nil
}

func (s *MemoryService) Update(ctx context.Context, id domain.MemoryID, input UpdateMemoryInput) (MemoryResult, error) {
	if err := s.ready(input.IdempotencyKey); err != nil { return MemoryResult{}, err }
	if !hasUpdate(input) { return MemoryResult{}, errors.New("update must contain at least one field") }
	fingerprint, err := requestFingerprint(struct {
		MemoryID domain.MemoryID
		Input UpdateMemoryInput
	}{id, input})
	if err != nil { return MemoryResult{}, err }

	var result MemoryResult
	err = s.store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		replayed, duplicate, err := replayedMemory(ctx, tx, input.IdempotencyKey, domain.OperationMemoryUpdated, fingerprint)
		if err != nil { return err }
		if duplicate {
			result = MemoryResult{Memory: replayed, Duplicate: true}
			return nil
		}
		memory, err := tx.Memories().GetMemory(ctx, id)
		if err != nil { return err }
		if memory.Status == domain.MemoryDeleted { return ports.ErrNotFound }

		applyUpdate(&memory, input)
		memory.UpdatedAt = s.now().UTC()
		if err := memory.Validate(); err != nil { return fmt.Errorf("validate updated memory: %w", err) }
		if err := tx.Memories().UpdateMemory(ctx, memory); err != nil { return err }
		if err := s.appendOperation(ctx, tx, domain.OperationMemoryUpdated, id, input.IdempotencyKey, fingerprint, "updated memory"); err != nil {
			return err
		}
		result = MemoryResult{Memory: memory}
		return nil
	})
	if err != nil { return MemoryResult{}, err }
	if err:=s.syncVectorIndex(ctx,result.Memory);err!=nil { return result,err }
	return result, nil
}

func (s *MemoryService) Archive(ctx context.Context, id domain.MemoryID, key string) (MemoryResult, error) {
	return s.transition(ctx, id, domain.MemoryArchived, key)
}

func (s *MemoryService) Restore(ctx context.Context, id domain.MemoryID, key string) (MemoryResult, error) {
	return s.transition(ctx, id, domain.MemoryActive, key)
}

// Expire marks a Memory as expired (valid_until elapsed). Expired Memories are
// excluded from default retrieval but kept for historical queries.
func (s *MemoryService) Expire(ctx context.Context, id domain.MemoryID, key string) (MemoryResult, error) {
	return s.transition(ctx, id, domain.MemoryStatusExpired, key)
}

// Supersede marks a Memory as replaced by a newer fact.
func (s *MemoryService) Supersede(ctx context.Context, id domain.MemoryID, key string) (MemoryResult, error) {
	return s.transition(ctx, id, domain.MemoryStatusSuperseded, key)
}

func (s *MemoryService) Delete(ctx context.Context, id domain.MemoryID, key string) (MemoryResult, error) {
	return s.transition(ctx, id, domain.MemoryDeleted, key)
}

func (s *MemoryService) transition(ctx context.Context, id domain.MemoryID, target domain.MemoryStatus, key string) (MemoryResult, error) {
	if err := s.ready(key); err != nil { return MemoryResult{}, err }
	opType, summary, err := transitionOperation(target)
	if err != nil { return MemoryResult{}, err }
	fingerprint, err := requestFingerprint(struct {
		MemoryID domain.MemoryID
		Target domain.MemoryStatus
	}{id, target})
	if err != nil { return MemoryResult{}, err }

	var result MemoryResult
	err = s.store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		replayed, duplicate, err := replayedMemory(ctx, tx, key, opType, fingerprint)
		if err != nil { return err }
		if duplicate {
			result = MemoryResult{Memory: replayed, Duplicate: true}
			return nil
		}
		memory, err := tx.Memories().GetMemory(ctx, id)
		if err != nil { return err }
		if memory.Status != target {
			if !memory.Status.CanTransitionTo(target) {
				return fmt.Errorf("illegal memory status transition %q -> %q", memory.Status, target)
			}
			memory.Status = target
			memory.UpdatedAt = s.now().UTC()
			switch target {
			case domain.MemoryDeleted:
				deletedAt := memory.UpdatedAt
				memory.DeletedAt = &deletedAt
			case domain.MemoryActive, domain.MemoryArchived:
				memory.DeletedAt = nil
			}
			if err := memory.Validate(); err != nil { return err }
			if err := tx.Memories().UpdateMemory(ctx, memory); err != nil { return err }
			if target == domain.MemoryDeleted {
				// MEM-009: forgetting must not leave relations pointing at a
				// deleted Memory. Delete the graph edges in the same
				// transaction (the sqlite relation repo implements the
				// merge-relation port; other storages may not).
				if relationRepo, ok := tx.Relations().(ports.MemoryMergeRelationRepository); ok {
					if err := relationRepo.DeleteRelationsForMemories(ctx, []domain.MemoryID{id}); err != nil {
						return fmt.Errorf("delete relations of deleted memory %s: %w", id, err)
					}
				}
			}
		}
		if err := s.appendOperation(ctx, tx, opType, id, key, fingerprint, summary); err != nil { return err }
		result = MemoryResult{Memory: memory}
		return nil
	})
	if err != nil { return MemoryResult{}, err }
	if err:=s.syncVectorIndex(ctx,result.Memory);err!=nil { return result,err }
	return result, nil
}

func (s *MemoryService) syncVectorIndex(ctx context.Context,memory domain.Memory) error {
	if s==nil || s.vectorIndexer==nil { return nil }
	if memory.ID=="" { return nil }
	if memory.Status==domain.MemoryDeleted || memory.Status==domain.MemoryStatusExpired || memory.Status==domain.MemoryStatusSuperseded {
		if err:=s.vectorIndexer.DeleteMemory(ctx,memory.ID);err!=nil {
			return fmt.Errorf("Memory transaction committed but vector deletion failed for %s; retry the same operation: %w",memory.ID,err)
		}
		return nil
	}
	if err:=s.vectorIndexer.IndexMemory(ctx,memory);err!=nil {
		return fmt.Errorf("Memory transaction committed but vector indexing failed for %s; retry the same operation: %w",memory.ID,err)
	}
	return nil
}

func (s *MemoryService) appendOperation(ctx context.Context, tx ports.Transaction, opType domain.OperationType, target domain.MemoryID, key, fingerprint, summary string) error {
	id, err := s.nextID()
	if err != nil { return err }
	return tx.Operations().AppendOperation(ctx, domain.MemoryOperation{
		ID: domain.OperationID(id), Type: opType, TargetMemoryID: target, ResultObjectID: string(target),
		IdempotencyKey: key, Fingerprint: fingerprint, Status: domain.OperationApplied,
		Summary: summary, CreatedAt: s.now().UTC(),
	})
}

func (s *MemoryService) nextID() (string, error) {
	id, err := s.newID()
	if err != nil { return "", err }
	if id == "" { return "", errors.New("ID generator returned an empty ID") }
	return id, nil
}

func (s *MemoryService) ready(key string) error {
	if err := s.checkStore(); err != nil { return err }
	if key == "" { return errors.New("idempotency key is required") }
	return nil
}

func (s *MemoryService) checkStore() error {
	if s == nil || s.store == nil { return errors.New("Core storage is not configured") }
	if s.newID == nil { return errors.New("Core ID generator is not configured") }
	if s.now == nil { return errors.New("Core clock is not configured") }
	return nil
}

func replayedMemory(ctx context.Context, tx ports.Transaction, key string, opType domain.OperationType, fingerprint string) (domain.Memory, bool, error) {
	existing, err := tx.Operations().FindOperationByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) { return domain.Memory{}, false, nil }
		return domain.Memory{}, false, err
	}
	if existing.Type != opType || existing.Fingerprint != fingerprint {
		return domain.Memory{}, false, ports.ErrIdempotencyConflict
	}
	memory, err := tx.Memories().GetMemory(ctx, existing.TargetMemoryID)
	if err != nil { return domain.Memory{}, false, fmt.Errorf("load memory from idempotent operation: %w", err) }
	if memory.Status == domain.MemoryDeleted {
		// A replay after deletion must not re-expose the deleted content.
		tombstone := domain.Memory{
			ID: memory.ID, Scope: memory.Scope, Status: domain.MemoryDeleted,
			DeletedAt: memory.DeletedAt,
		}
		return tombstone, true, nil
	}
	return memory, true, nil
}

func requestFingerprint(value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil { return "", fmt.Errorf("encode idempotency fingerprint: %w", err) }
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func hasUpdate(input UpdateMemoryInput) bool {
	return input.Content != nil || input.Type != nil || input.Importance != nil ||
		input.Confidence != nil || input.Tags != nil || input.Entities != nil ||
		input.Metadata != nil || input.SourceRef != nil
}

func applyUpdate(memory *domain.Memory, input UpdateMemoryInput) {
	if input.Content != nil { memory.Content = *input.Content }
	if input.Type != nil { memory.Type = *input.Type }
	if input.Importance != nil { memory.Importance = *input.Importance }
	if input.Confidence != nil { memory.Confidence = *input.Confidence }
	if input.Tags != nil { memory.Tags = *input.Tags }
	if input.Entities != nil { memory.Entities = *input.Entities }
	if input.Metadata != nil { memory.Metadata = *input.Metadata }
	if input.SourceRef != nil { memory.SourceRef = *input.SourceRef }
}

func transitionOperation(target domain.MemoryStatus) (domain.OperationType, string, error) {
	switch target {
	case domain.MemoryArchived:
		return domain.OperationMemoryArchived, "archived memory", nil
	case domain.MemoryActive:
		return domain.OperationMemoryRestored, "restored memory", nil
	case domain.MemoryDeleted:
		return domain.OperationMemoryDeleted, "soft-deleted memory", nil
	case domain.MemoryStatusExpired:
		return domain.OperationMemoryExpired, "expired memory", nil
	case domain.MemoryStatusSuperseded:
		return domain.OperationMemorySuperseded, "superseded memory", nil
	default:
		return "", "", fmt.Errorf("unsupported target memory status %q", target)
	}
}
