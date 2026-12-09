package app

import (
	"context"
	"fmt"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// MemoryService provides memory CRUD use cases (get / update / delete) that
// sit above the storage Port (docs 13 §7.4-7.6).
type MemoryService struct {
	store   storage.Store
	newID   IDGenerator
	indexer *VectorIndexer
}

// NewMemoryService builds a MemoryService. The indexer is optional (nil
// disables vector indexing).
func NewMemoryService(store storage.Store, newID IDGenerator, indexer *VectorIndexer) *MemoryService {
	return &MemoryService{store: store, newID: newID, indexer: indexer}
}

// CreateMemoryInput is an explicit memory creation request (docs 13 §7.3).
type CreateMemoryInput struct {
	Scope           Scope
	CognitiveType   domain.CognitiveType
	ContentCategory domain.ContentCategory
	Content         string
	Confidence      float64
	Importance      float64
}

// Create persists a memory explicitly (bypassing the formation pipeline).
func (s *MemoryService) Create(ctx context.Context, in CreateMemoryInput) (*domain.Memory, error) {
	scopeType, err := in.Scope.ResolveType()
	if err != nil {
		return nil, fmt.Errorf("resolve memory scope: %w", err)
	}
	now := time.Now().UTC()
	m := &domain.Memory{
		ID:                s.newID(),
		ScopeType:         scopeType,
		AgentID:           in.Scope.AgentID,
		ProjectID:         in.Scope.ProjectID,
		CognitiveType:     in.CognitiveType,
		ContentCategory:   in.ContentCategory,
		Content:           in.Content,
		NormalizedContent: normalize(in.Content),
		Confidence:        in.Confidence,
		Importance:        in.Importance,
		Status:            domain.StatusActive,
		CreatedAt:         now,
		UpdatedAt:         now,
		CurrentVersion:    1,
	}

	version := &domain.MemoryVersion{
		ID:              s.newID(),
		MemoryID:        m.ID,
		VersionNo:       1,
		Content:         m.Content,
		CognitiveType:   m.CognitiveType,
		ContentCategory: m.ContentCategory,
		Confidence:      m.Confidence,
		Importance:      m.Importance,
		Status:          m.Status,
		ChangeType:      "create",
		CreatedAt:       now,
		CreatedBy:       "user",
	}

	if err := s.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if err := tx.Memories().Create(ctx, m); err != nil {
			return err
		}
		return tx.Versions().Create(ctx, version)
	}); err != nil {
		return nil, fmt.Errorf("create memory: %w", err)
	}

	// Index the vector asynchronously-adjacent (best effort; index failure must
	// not invalidate the committed canonical memory, docs 06 §7.2).
	if s.indexer != nil {
		if err := s.indexer.IndexMemory(ctx, m); err != nil {
			// Log-and-continue: canonical data is authoritative.
			_ = err
		}
	}
	return m, nil
}

// Get returns a memory by ID.
func (s *MemoryService) Get(ctx context.Context, id domain.ID) (*domain.Memory, error) {
	m, err := s.store.Memories().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Status == domain.StatusDeleted || m.Status == domain.StatusRejected {
		return nil, &storage.ErrNotFound{Resource: "memory"}
	}
	return m, nil
}

// GetScoped returns a memory only when it is visible in the requesting
// agent/project context. It returns not-found for out-of-scope memories so
// callers cannot use the endpoint to probe private memory IDs.
func (s *MemoryService) GetScoped(ctx context.Context, id domain.ID, scope Scope) (*domain.Memory, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !memoryVisibleToScope(m, scope) {
		return nil, &storage.ErrNotFound{Resource: "memory"}
	}
	return m, nil
}

// memoryVisibleToScope applies the same logical visibility rules used by
// retrieval to direct memory access paths.
func memoryVisibleToScope(m *domain.Memory, scope Scope) bool {
	if m == nil {
		return false
	}
	switch m.EffectiveScopeType() {
	case domain.ScopePersonal:
		return true
	case domain.ScopeProject:
		return scope.ProjectID != "" && scope.ProjectID == m.ProjectID
	case domain.ScopeAgentPrivate:
		return scope.AgentID != "" && scope.AgentID == m.AgentID
	default:
		return false
	}
}

// UpdateInput is a memory update request (docs 13 §7.5).
type UpdateInput struct {
	Content         *string
	CognitiveType   *domain.CognitiveType
	ContentCategory *domain.ContentCategory
	Confidence      *float64
	Importance      *float64
	Status          *domain.LifecycleStatus
}

// Update applies a partial update to a memory, creating a new version to
// preserve history (docs 08 §8, §10).
func (s *MemoryService) Update(ctx context.Context, id domain.ID, in UpdateInput) (*domain.Memory, error) {
	m, err := s.store.Memories().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Status == domain.StatusDeleted || m.Status == domain.StatusRejected {
		return nil, &storage.ErrNotFound{Resource: "memory"}
	}

	if in.Content != nil {
		m.Content = *in.Content
		m.NormalizedContent = normalize(*in.Content)
	}
	if in.CognitiveType != nil {
		m.CognitiveType = *in.CognitiveType
	}
	if in.ContentCategory != nil {
		m.ContentCategory = *in.ContentCategory
	}
	if in.Confidence != nil {
		m.Confidence = *in.Confidence
	}
	if in.Importance != nil {
		m.Importance = *in.Importance
	}
	if in.Status != nil {
		if !in.Status.Valid() {
			return nil, fmt.Errorf("invalid lifecycle status %q", string(*in.Status))
		}
		if !m.Status.TransitionAllowed(*in.Status) {
			return nil, fmt.Errorf("illegal status transition %q -> %q", m.Status, *in.Status)
		}
		m.Status = *in.Status
	}
	m.UpdatedAt = time.Now().UTC()
	m.CurrentVersion++

	version := &domain.MemoryVersion{
		ID:              s.newID(),
		MemoryID:        m.ID,
		VersionNo:       m.CurrentVersion,
		Content:         m.Content,
		CognitiveType:   m.CognitiveType,
		ContentCategory: m.ContentCategory,
		Confidence:      m.Confidence,
		Importance:      m.Importance,
		Status:          m.Status,
		ChangeType:      "update",
		ChangeReason:    "user update",
		CreatedAt:       time.Now().UTC(),
		CreatedBy:       "user",
	}

	if err := s.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if err := tx.Memories().Update(ctx, m); err != nil {
			return err
		}
		return tx.Versions().Create(ctx, version)
	}); err != nil {
		return nil, fmt.Errorf("update memory: %w", err)
	}

	// Keep the derived vector index aligned with the committed lifecycle and
	// content. Deleted and rejected memories are excluded from every retrieval
	// mode, so they must not retain a derived vector.
	if s.indexer != nil {
		if m.Status == domain.StatusDeleted {
			_ = s.indexer.DeindexMemory(ctx, m.ID)
		} else if in.Content != nil {
			_ = s.indexer.IndexMemory(ctx, m)
		}
	}

	return m, nil
}

// UpdateScoped applies an update only when the target memory is visible to
// the requesting agent/project context.
func (s *MemoryService) UpdateScoped(ctx context.Context, id domain.ID, scope Scope, in UpdateInput) (*domain.Memory, error) {
	if _, err := s.GetScoped(ctx, id, scope); err != nil {
		return nil, err
	}
	return s.Update(ctx, id, in)
}

// Delete performs a logical delete (docs 08 §12).
func (s *MemoryService) Delete(ctx context.Context, id domain.ID) error {
	if err := s.store.Memories().Delete(ctx, id); err != nil {
		return err
	}
	if s.indexer != nil {
		_ = s.indexer.DeindexMemory(ctx, id)
	}
	return nil
}

// DeleteScoped deletes a memory only when it is visible to the requesting
// agent/project context.
func (s *MemoryService) DeleteScoped(ctx context.Context, id domain.ID, scope Scope) error {
	if _, err := s.GetScoped(ctx, id, scope); err != nil {
		return err
	}
	return s.Delete(ctx, id)
}

// List returns memories by status (all non-deleted when statuses is empty),
// for the inspector (docs PRD §5.8).
func (s *MemoryService) List(ctx context.Context, statuses []domain.LifecycleStatus, limit int) ([]domain.Memory, error) {
	results, err := s.store.Memories().List(ctx, domain.SearchFilter{}, statuses, limit)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Memory, 0, len(results))
	for _, r := range results {
		out = append(out, *r.Memory)
	}
	return out, nil
}

// ListEntities returns all entities (for the inspector).
func (s *MemoryService) ListEntities(ctx context.Context, limit int) ([]domain.Entity, error) {
	entities, err := s.store.Entities().List(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Entity, 0, len(entities))
	for _, e := range entities {
		out = append(out, *e)
	}
	return out, nil
}
