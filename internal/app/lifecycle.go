package app

import (
	"context"
	"fmt"
	"log/slog"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// Resolver performs the dedup cascade (docs 05 §8): exact hash → normalized
// content → semantic (LLM) comparison, and returns the resolution kind plus
// the existing memory it relates to (if any).
type Resolver struct {
	store   storage.Store
	model   Model
	logger  *slog.Logger
	indexer *VectorIndexer
}

// NewResolver builds a Resolver.
func NewResolver(store storage.Store, model Model, logger *slog.Logger) *Resolver {
	if logger == nil {
		logger = slog.Default()
	}
	return &Resolver{store: store, model: model, logger: logger}
}

// SetIndexer attaches an optional vector indexer so created memories are also
// indexed (nil disables vector indexing).
func (r *Resolver) SetIndexer(indexer *VectorIndexer) {
	r.indexer = indexer
}

// Resolution is the outcome of resolving a candidate against existing memories.
type Resolution struct {
	Kind     domain.ResolutionKind
	Existing *domain.Memory // non-nil when the candidate relates to an existing memory
}

// Resolve determines what a candidate should do relative to existing memories.
// The cascade is: exact normalized match → recall candidates (keyword) →
// semantic (LLM) comparison (docs 05 §8).
func (r *Resolver) Resolve(ctx context.Context, cand *domain.Candidate, scope Scope) (Resolution, error) {
	scopeType, err := scope.ResolveType()
	if err != nil {
		return Resolution{}, fmt.Errorf("resolve candidate scope: %w", err)
	}
	filter := domain.SearchFilter{
		AgentID:   scope.AgentID,
		ProjectID: scope.ProjectID,
		ScopeTypes: resolverComparableScopes(scopeType),
	}

	// Cascade step 1: exact normalized-content match (deterministic).
	normalized := normalize(cand.Content)
	recalled, err := r.store.Memories().ListActive(ctx, filter, 20)
	if err != nil {
		return Resolution{}, err
	}

	for _, res := range recalled {
		existing := res.Memory
		if normalize(existing.Content) == normalized {
			return Resolution{Kind: domain.ResolutionDuplicate, Existing: existing}, nil
		}
	}

	// Cascade step 2: semantic comparison against the recalled candidates. We
	// compare up to maxCompareCandidates (not just the top-1) because the most
	// recently updated memory is not necessarily the one a candidate relates
	// to. We stop at the first non-"unrelated" relationship.
	if r.model != nil {
		n := len(recalled)
		if n > maxCompareCandidates {
			n = maxCompareCandidates
		}
		for i := 0; i < n; i++ {
			existing := recalled[i].Memory
			kind, _, err := r.model.Compare(ctx, cand.Content, existing.Content)
			if err != nil {
				r.logger.Warn("semantic compare failed; skip candidate", "err", err)
				continue
			}
			if kind != domain.ResolutionUnrelated && kind != domain.ResolutionNew {
				return Resolution{Kind: kind, Existing: existing}, nil
			}
		}
	}

	return Resolution{Kind: domain.ResolutionNew}, nil
}

// resolverComparableScopes limits dedup comparisons to the incoming scope
// and the global layer. Other project or agent-private memories are unrelated.
func resolverComparableScopes(scopeType domain.ScopeType) []domain.ScopeType {
	switch scopeType {
	case domain.ScopeProject:
		return []domain.ScopeType{domain.ScopePersonal, domain.ScopeProject}
	case domain.ScopeAgentPrivate:
		return []domain.ScopeType{domain.ScopePersonal, domain.ScopeAgentPrivate}
	default:
		return []domain.ScopeType{domain.ScopePersonal}
	}
}

func eventScopeType(evt *domain.Event) domain.ScopeType {
	if evt == nil {
		return domain.ScopePersonal
	}
	if evt.ScopeType.Valid() {
		return evt.ScopeType
	}
	if evt.ProjectID != "" {
		return domain.ScopeProject
	}
	return domain.ScopePersonal
}

// maxCompareCandidates bounds the number of semantic comparisons per candidate
// to keep LLM cost bounded (docs 05 §13).
const maxCompareCandidates = 3

// ApplyResolution applies the resolved action, returning the resulting memory
// (nil for duplicate/reinforcement where no new memory is created).
func (r *Resolver) ApplyResolution(ctx context.Context, evt *domain.Event, cand *domain.Candidate, res Resolution) error {
	switch res.Kind {
	case domain.ResolutionDuplicate, domain.ResolutionReinforcement:
		// No new memory; reinforcement could bump confidence, but for the
		// baseline we treat duplicate as a no-op (docs 08 §5).
		return nil

	case domain.ResolutionSupersede:
		// A narrower project/private fact must never supersede a global fact.
		// Cross-scope refinement is represented as a new scoped memory.
		if res.Existing == nil || res.Existing.EffectiveScopeType() != eventScopeType(evt) {
			return r.createMemory(ctx, evt, cand)
		}
		return r.createMemoryWithStatusAndSupersede(ctx, evt, cand, domain.StatusActive, res.Existing.ID)

	case domain.ResolutionConflict:
		// Keep both: create the new memory with pending_review status so a
		// human can resolve the conflict (docs 08 §9).
		return r.createMemoryWithStatus(ctx, evt, cand, domain.StatusPendingReview)

	case domain.ResolutionRefine:
		// Refine adds a detail/qualifier to an existing memory: update it (new
		// version), preserving the memory ID (docs 08 §8).
		if res.Existing != nil && res.Existing.EffectiveScopeType() == eventScopeType(evt) {
			return r.refineMemory(ctx, res.Existing, cand)
		}
		return r.createMemory(ctx, evt, cand)

	case domain.ResolutionNew, domain.ResolutionUnrelated:
		// Create a new memory.
		return r.createMemory(ctx, evt, cand)

	default:
		return r.createMemory(ctx, evt, cand)
	}
}

func (r *Resolver) createMemory(ctx context.Context, evt *domain.Event, cand *domain.Candidate) error {
	return r.createMemoryWithStatus(ctx, evt, cand, domain.StatusActive)
}

// refineMemory updates an existing memory with refined content, creating a new
// version (preserving the memory ID) rather than creating a duplicate memory
// (docs 08 §8).
func (r *Resolver) refineMemory(ctx context.Context, existing *domain.Memory, cand *domain.Candidate) error {
	existing.Content = cand.Content
	existing.NormalizedContent = normalize(cand.Content)
	if cand.Confidence > 0 {
		existing.Confidence = cand.Confidence
	}
	if cand.Importance > 0 {
		existing.Importance = cand.Importance
	}
	existing.UpdatedAt = now()
	existing.CurrentVersion++

	version := &domain.MemoryVersion{
		ID:              UUID(),
		MemoryID:        existing.ID,
		VersionNo:       existing.CurrentVersion,
		Content:         existing.Content,
		CognitiveType:   existing.CognitiveType,
		ContentCategory: existing.ContentCategory,
		Confidence:      existing.Confidence,
		Importance:      existing.Importance,
		Status:          existing.Status,
		ChangeType:      "refine",
		CreatedAt:       now(),
		CreatedBy:       "resolver",
	}

	if err := r.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if err := tx.Memories().Update(ctx, existing); err != nil {
			return err
		}
		return tx.Versions().Create(ctx, version)
	}); err != nil {
		return err
	}

	// Refinement changes canonical content in place. Refresh the derived
	// vector after the transaction commits; indexing remains best effort so
	// a vector-provider failure cannot roll back the authoritative memory.
	if r.indexer != nil {
		if err := r.indexer.IndexMemory(ctx, existing); err != nil {
			r.logger.Warn("reindex refined memory failed", "memory_id", existing.ID.String(), "err", err)
		}
	}
	return nil
}

// createMemoryWithStatus persists a new memory (plus version + source) in one
// transaction, mirroring persistCandidate but honoring an explicit status.
func (r *Resolver) createMemoryWithStatus(ctx context.Context, evt *domain.Event, cand *domain.Candidate, status domain.LifecycleStatus) error {
	return r.createMemoryWithStatusAndSupersede(ctx, evt, cand, status, "")
}

// createMemoryWithStatusAndSupersede persists source + replacement memory +
// version and optionally supersedes the previous memory in one transaction.
func (r *Resolver) createMemoryWithStatusAndSupersede(ctx context.Context, evt *domain.Event, cand *domain.Candidate, status domain.LifecycleStatus, supersededID domain.ID) error {
	sourceID := UUID()
	source := &domain.Source{
		ID:              sourceID,
		SourceType:      domain.SourceType("conversation"),
		SourceRef:       evt.SourceRef,
		SourceEventID:   evt.ID,
		EvidencePointer: cand.Evidence.SourceRef,
		Actor:           evt.AgentID,
		TrustLevel:      1.0,
		CreatedAt:       now(),
	}

	memID := UUID()
	scopeType := evt.ScopeType
	if scopeType == "" {
		if evt.ProjectID != "" {
			scopeType = domain.ScopeProject
		} else {
			scopeType = domain.ScopePersonal
		}
	}
	mem := &domain.Memory{
		ID:                memID,
		ScopeType:         scopeType,
		AgentID:           evt.AgentID,
		ProjectID:         evt.ProjectID,
		CognitiveType:     cand.CognitiveType,
		ContentCategory:   cand.ContentCategory,
		Content:           cand.Content,
		NormalizedContent: normalize(cand.Content),
		Confidence:        cand.Confidence,
		Importance:        cand.Importance,
		Status:            status,
		CreatedAt:         now(),
		UpdatedAt:         now(),
		CurrentVersion:    1,
	}

	version := &domain.MemoryVersion{
		ID:              UUID(),
		MemoryID:        memID,
		VersionNo:       1,
		Content:         cand.Content,
		CognitiveType:   cand.CognitiveType,
		ContentCategory: cand.ContentCategory,
		Confidence:      cand.Confidence,
		Importance:      cand.Importance,
		Status:          status,
		ChangeType:      "create",
		SourceID:        sourceID,
		CreatedAt:       now(),
		CreatedBy:       evt.AgentID,
	}

	if err := r.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if supersededID != "" {
			if err := tx.Memories().UpdateStatus(ctx, supersededID, domain.StatusSuperseded); err != nil {
				return err
			}
		}
		if err := tx.Sources().Create(ctx, source); err != nil {
			return err
		}
		if err := tx.Memories().Create(ctx, mem); err != nil {
			return err
		}
		return tx.Versions().Create(ctx, version)
	}); err != nil {
		return err
	}

	if r.indexer != nil {
		_ = r.indexer.IndexMemory(ctx, mem)
	}

	// Extract and link entities (best effort; failure must not invalidate the
	// committed memory, docs 06 §4.6-4.8).
	r.linkEntities(ctx, mem)
	return nil
}

// linkEntities extracts entities from a memory's content and links them
// (upsert entity + memory_entity link). Runs after the memory is committed;
// entity-linking failure is non-fatal (docs 06 §7.2).
func (r *Resolver) linkEntities(ctx context.Context, mem *domain.Memory) {
	if r.model == nil {
		return
	}
	entities, _, err := r.model.ExtractEntities(ctx, mem.Content)
	if err != nil {
		r.logger.Warn("entity extraction failed", "memory_id", mem.ID.String(), "err", err)
		return
	}

	for _, e := range entities {
		if e.NormalizedName == "" {
			continue
		}
		// Upsert: reuse existing entity by normalized name, else create.
		existing, err := r.store.Entities().GetByNormalizedName(ctx, e.NormalizedName)
		if err != nil {
			e.ID = UUID()
			e.CreatedAt = now()
			e.UpdatedAt = now()
			if createErr := r.store.Entities().Create(ctx, &e); createErr != nil {
				// Another concurrent ingestion may have inserted the same
				// normalized entity after our lookup. Re-read the canonical row.
				existing, err = r.store.Entities().GetByNormalizedName(ctx, e.NormalizedName)
				if err != nil {
					r.logger.Warn("create entity failed", "name", e.CanonicalName, "err", createErr)
					continue
				}
			} else {
				existing = &e
			}
		}
		_ = r.store.Relations().LinkMemoryEntity(ctx, mem.ID, existing.ID, "mentions")
	}
}
