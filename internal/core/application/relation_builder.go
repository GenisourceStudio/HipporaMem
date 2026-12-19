package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// RelationBuilderConfig configures the automatic edge builder. Zero values are
// replaced by DefaultRelationBuilderConfig.
type RelationBuilderConfig struct {
	Enabled bool
	// EntityMaxPerEntity caps related_to edges created for one shared entity.
	EntityMaxPerEntity int
	// SemanticMax caps semantic-similarity edges per new Memory.
	SemanticMax int
	// SemanticThreshold is the cosine similarity floor for a semantic edge.
	SemanticThreshold float64
	// TemporalWindow is the max distance for a temporal adjacency edge.
	TemporalWindow time.Duration
	// TemporalMax caps temporal adjacency edges per new Memory.
	TemporalMax int
	// TotalMax caps all auto edges per new Memory.
	TotalMax int
}

func DefaultRelationBuilderConfig() RelationBuilderConfig {
	return RelationBuilderConfig{
		Enabled: true, EntityMaxPerEntity: 5, SemanticMax: 3, SemanticThreshold: 0.75,
		TemporalWindow: 24 * time.Hour, TemporalMax: 10, TotalMax: 20,
	}
}

func (c RelationBuilderConfig) normalized() RelationBuilderConfig {
	d := DefaultRelationBuilderConfig()
	if c.EntityMaxPerEntity <= 0 {
		c.EntityMaxPerEntity = d.EntityMaxPerEntity
	}
	if c.SemanticMax <= 0 {
		c.SemanticMax = d.SemanticMax
	}
	if c.SemanticThreshold <= 0 {
		c.SemanticThreshold = d.SemanticThreshold
	}
	if c.TemporalWindow <= 0 {
		c.TemporalWindow = d.TemporalWindow
	}
	if c.TemporalMax <= 0 {
		c.TemporalMax = d.TemporalMax
	}
	if c.TotalMax <= 0 {
		c.TotalMax = d.TotalMax
	}
	return c
}

// RelationBuilder builds low-cost "weak" edges for a Memory at write time
// (Background Worker design: dual-layer storage + automatic edge building).
// It creates derived_from and related_to edges only; it never creates
// duplicates edges (high similarity != duplicate) and never creates
// supports/contradicts (those come from Consolidation adjudication).
type RelationBuilder struct {
	store ports.CoreStorage
	newID IDGenerator
	now   func() time.Time
	cfg   RelationBuilderConfig
	// embed is optional: when set, semantic similarity edges are built from
	// content embeddings (Embed(ctx, content)).
	embed func(context.Context, string) (ports.Vector, error)
	// sourceLookup optionally finds Memories sharing a source_record_id.
	sourceLookup SourceRecordMemoryLookup
	// facets is the optional facet-search capability (entity/tag/recency).
	facets ports.MemoryFacetSearch
}

// SourceRecordMemoryLookup is an optional capability to list Memories by
// their source_record_id (used for the derived_from rule).
type SourceRecordMemoryLookup interface {
	ListMemoriesBySourceRecordID(ctx context.Context, sourceRecordID string, limit int) ([]domain.Memory, error)
}

func NewRelationBuilder(store ports.CoreStorage, newID IDGenerator, cfg RelationBuilderConfig) *RelationBuilder {
	if newID == nil {
		newID = randomID
	}
	return &RelationBuilder{store: store, newID: newID, now: time.Now, cfg: cfg.normalized()}
}

func (b *RelationBuilder) WithEmbedder(fn func(context.Context, string) (ports.Vector, error)) *RelationBuilder {
	b.embed = fn
	return b
}

func (b *RelationBuilder) WithSourceRecordLookup(l SourceRecordMemoryLookup) *RelationBuilder {
	b.sourceLookup = l
	return b
}

// WithFacetSearch sets the entity/recency facet-search capability (typically
// the same sqlitecore store). Without it only derived_from edges are built.
func (b *RelationBuilder) WithFacetSearch(f ports.MemoryFacetSearch) *RelationBuilder {
	b.facets = f
	return b
}

// BuildFor creates automatic edges for memory and returns them. It is
// idempotent: existing edges (same pair + type) are skipped by the store's
// UNIQUE(source,target,type) constraint (insert conflict errors are ignored).
func (b *RelationBuilder) BuildFor(ctx context.Context, memory domain.Memory) ([]domain.MemoryRelation, error) {
	if b == nil || b.store == nil {
		return nil, errors.New("relation builder is not configured")
	}
	if !b.cfg.Enabled {
		return nil, nil
	}
	if memory.ID == "" {
		return nil, errors.New("relation builder requires a memory id")
	}

	type candidate struct {
		rel    domain.MemoryRelation
		weight float64
	}
	cands := make([]candidate, 0, 24)
	now := b.now().UTC()
	seen := map[string]bool{}
	add := func(to domain.MemoryID, kind domain.RelationType, weight float64, md map[string]string) {
		if to == "" || to == memory.ID || weight <= 0 {
			return
		}
		key := string(kind) + "|" + string(to)
		if seen[key] {
			return
		}
		seen[key] = true
		from, to2, err := domain.NormalizeRelationEndpoints(kind, memory.ID, to)
		if err != nil {
			return
		}
		cands = append(cands, candidate{rel: domain.MemoryRelation{From: from, To: to2, Type: kind, Weight: weight, Metadata: md, CreatedAt: now}, weight: weight})
	}

	// Rule 1: same-source derived_from.
	if memory.SourceRecordID != "" && b.sourceLookup != nil {
		siblings, err := b.sourceLookup.ListMemoriesBySourceRecordID(ctx, memory.SourceRecordID, 50)
		if err != nil {
			return nil, fmt.Errorf("lookup source record siblings: %w", err)
		}
		for _, s := range siblings {
			if s.ID == memory.ID {
				continue
			}
			add(s.ID, domain.RelationDerivedFrom, 0.9, map[string]string{"rule": "derived_from_same_source"})
		}
	}

	// Rule 2: entity co-occurrence related_to.
	if len(memory.Entities) > 0 {
		entitySet := stringSet(memory.Entities)
		perEntity := map[domain.MemoryID]int{}
		for _, entity := range memory.Entities {
			if b.facets == nil { break }
			relevant, err := b.facets.SearchMemoriesByEntity(ctx, domain.MemorySearchRequest{
				Query: entity, VisibleScopes: []domain.Scope{memory.Scope}, Limit: 20,
			})
			if err != nil {
				return nil, fmt.Errorf("search memories by entity %q: %w", entity, err)
			}
			for _, m := range relevant {
				if m.ID == memory.ID {
					continue
				}
				if perEntity[m.ID] >= b.cfg.EntityMaxPerEntity {
					continue
				}
				other := stringSet(m.Entities)
				inter := 0
				for e := range entitySet {
					if other[e] {
						inter++
					}
				}
				if inter == 0 {
					continue
				}
				ratio := float64(inter) / float64(len(entitySet))
				if ratio > 1 {
					ratio = 1
				}
				add(m.ID, domain.RelationRelatedTo, 0.3*ratio, map[string]string{"rule": "entity_cooccurrence"})
				perEntity[m.ID]++
			}
		}
	}

	// Rule 3: semantic similarity related_to (optional embedder).
	if b.embed != nil && memory.Content != "" {
		qv, err := b.embed(ctx, memory.Content)
		if err == nil && qv != nil {
			// Compare against recent memories in the same scope (bounded pool).
			var pool []domain.Memory
			var perr error
			if b.facets == nil {
				perr = errors.New("no facet search")
			} else {
				pool, perr = b.facets.SearchRecentMemories(ctx, domain.MemorySearchRequest{VisibleScopes: []domain.Scope{memory.Scope}, Limit: 200})
			}
			if perr == nil {
				type scored struct {
					id  domain.MemoryID
					sim float64
				}
				hits := make([]scored, 0)
				for _, m := range pool {
					if m.ID == memory.ID || m.Content == "" {
						continue
					}
					ov, e := b.embed(ctx, m.Content)
					if e != nil || ov == nil {
						continue
					}
					sim := qv.Similarity(ov)
					if sim >= b.cfg.SemanticThreshold {
						hits = append(hits, scored{m.ID, sim})
					}
				}
				sort.Slice(hits, func(i, j int) bool { return hits[i].sim > hits[j].sim })
				if len(hits) > b.cfg.SemanticMax {
					hits = hits[:b.cfg.SemanticMax]
				}
				for _, h := range hits {
					add(h.id, domain.RelationRelatedTo, 0.2*h.sim, map[string]string{"rule": "semantic_similarity"})
				}
			}
		}
	}

	// Rule 4: temporal adjacency related_to (same scope within window).
	if b.facets != nil && !memory.CreatedAt.IsZero() {
		recent, err := b.facets.SearchRecentMemories(ctx, domain.MemorySearchRequest{VisibleScopes: []domain.Scope{memory.Scope}, Limit: 100})
		if err == nil {
			type scored struct {
				id    domain.MemoryID
				hours float64
			}
			hits := make([]scored, 0)
			for _, m := range recent {
				if m.ID == memory.ID || m.CreatedAt.IsZero() {
					continue
				}
				d := memory.CreatedAt.Sub(m.CreatedAt)
				if d < 0 {
					d = -d
				}
				if d > b.cfg.TemporalWindow {
					continue
				}
				hits = append(hits, scored{m.ID, d.Hours()})
			}
			sort.Slice(hits, func(i, j int) bool { return hits[i].hours < hits[j].hours })
			if len(hits) > b.cfg.TemporalMax {
				hits = hits[:b.cfg.TemporalMax]
			}
			for _, h := range hits {
				add(h.id, domain.RelationRelatedTo, 0.2/(1+h.hours), map[string]string{"rule": "temporal_adjacency"})
			}
		}
	}

	// Enforce TotalMax by weight (descending), then persist.
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].weight > cands[j].weight })
	if len(cands) > b.cfg.TotalMax {
		cands = cands[:b.cfg.TotalMax]
	}
	out := make([]domain.MemoryRelation, 0, len(cands))
	for _, c := range cands {
		id, err := b.newID()
		if err != nil {
			return nil, err
		}
		rel := c.rel
		rel.ID = domain.RelationID(id)
		if err := rel.Validate(); err != nil {
			continue
		}
		if err := b.store.CreateRelation(ctx, rel); err != nil {
			// UNIQUE conflict = edge already exists (idempotent replay); skip.
			if isUniqueConstraintError(err) {
				continue
			}
			return out, fmt.Errorf("create auto relation: %w", err)
		}
		out = append(out, rel)
	}
	return out, nil
}

func stringSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		v = strings.TrimSpace(strings.ToLower(v))
		if v != "" {
			out[v] = true
		}
	}
	return out
}


func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed: unique")
}
