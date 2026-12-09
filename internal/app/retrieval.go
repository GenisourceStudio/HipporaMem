package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// SearchInput is a retrieval request (docs 07 §4).
type SearchInput struct {
	Query       string
	Scope       Scope
	Filters     SearchFilters
	TopK        int
	TokenBudget int
}

// SearchFilters constrains a search (docs 07 §4).
type SearchFilters struct {
	CognitiveTypes    []domain.CognitiveType
	ContentCategories []domain.ContentCategory
	IncludeArchived   bool
	AsOf              *time.Time
}

// SearchOutput is the assembled context bundle plus route accounting.
type SearchOutput struct {
	Bundle *domain.ContextBundle
}

// RetrievalService orchestrates multi-route retrieval, candidate fusion,
// ranking, dedup, and context assembly (docs 07).
type RetrievalService struct {
	store    storage.Store
	embedder storage.Embedder
	index    storage.VectorIndex
}

// NewRetrievalService builds a RetrievalService. The embedder and vector index
// are optional (nil disables the vector route); pass them to enable hybrid
// keyword+vector retrieval (docs 07 §6).
func NewRetrievalService(store storage.Store, embedder storage.Embedder, index storage.VectorIndex) *RetrievalService {
	return &RetrievalService{store: store, embedder: embedder, index: index}
}

// Search runs the retrieval pipeline and returns a Context Bundle.
func (s *RetrievalService) Search(ctx context.Context, in SearchInput) (*SearchOutput, error) {
	topK := in.TopK
	if topK <= 0 {
		topK = 20
	}

	filter := domain.SearchFilter{
		CognitiveTypes:    in.Filters.CognitiveTypes,
		ContentCategories: in.Filters.ContentCategories,
		IncludeArchived:   in.Filters.IncludeArchived,
		AsOf:              in.Filters.AsOf,
		AgentID:           in.Scope.AgentID,
		ProjectID:         in.Scope.ProjectID,
	}

	var vec storage.Vector
	if s.embedder != nil && s.index != nil {
		var err error
		vec, err = s.embedder.Embed(ctx, in.Query)
		if err != nil {
			return nil, err
		}
	}

	return s.searchWithVec(ctx, in, filter, topK, vec)
}

// searchWithVec runs the multi-route pipeline for one scope, reusing a
// precomputed query vector (nil disables the vector route).
func (s *RetrievalService) searchWithVec(ctx context.Context, in SearchInput, filter domain.SearchFilter, topK int, vec storage.Vector) (*SearchOutput, error) {
	// Multi-route recall (docs 07 §6): keyword (FTS5/bigram) and, when enabled,
	// vector (semantic). Routes run independently; results are fused.
	keywordResults, err := s.store.Memories().Search(ctx, in.Query, filter, topK*2)
	if err != nil {
		return nil, err
	}

	var vectorResults []domain.SearchResult
	if vec != nil && s.index != nil {
		vectorResults, err = s.searchVectorWithVec(ctx, vec, filter, topK*2)
		if err != nil {
			return nil, err
		}
	}

	// Candidate fusion via RRF over the routes (docs 07 §8).
	fused := rrfFuse(keywordResults, vectorResults)

	// Deduplication by normalized content (docs 07 §10).
	fused = dedupe(fused)

	// Respect the caller's TopK: the caller asked for at most `topK` ranked
	// items, and the token budget is a secondary cap applied during assembly.
	if len(fused) > topK {
		fused = fused[:topK]
	}

	// Context assembly + token budget (docs 07 §11, §12).
	bundle := s.assemble(in.Query, fused, in.TokenBudget)

	return &SearchOutput{Bundle: bundle}, nil
}

// SearchMulti runs the retrieval pipeline once per scope and merges the
// results, embedding the query a single time. It exists because embedding is a
// network round trip: searching N scopes with Search() would pay it N times for
// the same text (docs 18 §10.5).
//
// Results are interleaved per scope in scope order. Ordering within the merged
// set is left to the caller (the LoCoMo runner re-ranks by RawSimilarity).
func (s *RetrievalService) SearchMulti(ctx context.Context, query string, scopes []Scope, topK int) (*SearchOutput, error) {
	if len(scopes) == 0 {
		return &SearchOutput{Bundle: &domain.ContextBundle{Items: nil}}, nil
	}

	// Embed once, then reuse for every scope.
	var vec storage.Vector
	if s.embedder != nil && s.index != nil {
		v, err := s.embedder.Embed(ctx, query)
		if err != nil {
			return nil, err
		}
		vec = v
	}

	merged := &domain.ContextBundle{}
	var routes []string
	estTokens := 0
	truncated := false

	for _, scope := range scopes {
		filter := domain.SearchFilter{
			AgentID:   scope.AgentID,
			ProjectID: scope.ProjectID,
		}
		out, err := s.searchWithVec(ctx, SearchInput{Query: query, Scope: scope, TopK: topK}, filter, topK, vec)
		if err != nil {
			return nil, err
		}
		merged.Items = append(merged.Items, out.Bundle.Items...)
		routes = mergeRoutes(routes, out.Bundle.Meta.RetrievalRoutes)
		estTokens += out.Bundle.Meta.EstimatedTokens
		if out.Bundle.Meta.Truncated {
			truncated = true
		}
	}

	// A global or project memory is intentionally visible in more than one
	// requested scope. Merge the fan-out by canonical memory ID so shared
	// memories are emitted once rather than duplicated per agent.
	seen := make(map[string]bool, len(merged.Items))
	uniqueItems := make([]domain.ContextItem, 0, len(merged.Items))
	estTokens = 0
	for _, item := range merged.Items {
		if seen[item.MemoryID] {
			continue
		}
		seen[item.MemoryID] = true
		uniqueItems = append(uniqueItems, item)
		estTokens += estimateTokens(item.Content)
	}
	merged.Items = uniqueItems

	merged.Meta = domain.ContextMeta{
		EstimatedTokens: estTokens,
		RetrievalRoutes: routes,
		Truncated:       truncated,
	}
	return &SearchOutput{Bundle: merged}, nil
}

// vectorMinSimilarity is the minimum cosine similarity for the vector route to
// surface a memory. Below this the lexical match is too weak to be useful and
// would only flood the candidate set (Stage 0 tuning; docs 07 §6.3).
const vectorMinSimilarity = 0.15

// searchVector embeds the query, runs the vector index, and loads the matching
// memories (re-applying scope/lifecycle filters server-side, docs 07 §5).
func (s *RetrievalService) searchVector(ctx context.Context, query string, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error) {
	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, err
	}
	return s.searchVectorWithVec(ctx, vec, filter, limit)
}

// searchVectorWithVec runs the vector route using an already-embedded query
// vector. Embedding is the expensive part of retrieval (one network round trip
// per call), so callers searching several scopes for the same query should
// embed once and reuse the vector here (docs 18 §10.5).
func (s *RetrievalService) searchVectorWithVec(ctx context.Context, vec storage.Vector, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error) {
	// Vector indexes rank globally, while visibility and lifecycle rules are
	// applied against canonical memories below. Asking for only the global
	// top-N before filtering can let unrelated scopes (or deleted/stale rows)
	// crowd out every eligible result. Request all qualifying hits, then apply
	// the caller's limit after authoritative filtering.
	hits, err := s.index.Search(ctx, vec, 0, vectorMinSimilarity)
	if err != nil {
		return nil, err
	}

	var out []domain.SearchResult
	for _, hit := range hits {
		m, err := s.store.Memories().Get(ctx, hit.MemoryID)
		if err != nil {
			continue // memory may have been deleted concurrently
		}
		// Re-apply lifecycle + scope filters (defense in depth, docs 07 §5).
		if !matchesFilter(m, filter) {
			continue
		}
		out = append(out, domain.SearchResult{
			Memory:         m,
			RelevanceScore: hit.Similarity,
			RawSimilarity:  hit.Similarity,
			MatchedRoutes:  []string{"vector"},
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// matchesFilter checks a loaded memory against lifecycle + scope constraints.
func matchesFilter(m *domain.Memory, f domain.SearchFilter) bool {
	if !m.Status.IsCurrent() {
		if f.IncludeArchived {
			// Historical states are allowed only when explicitly requested.
			switch m.Status {
			case domain.StatusArchived, domain.StatusSuperseded, domain.StatusExpired:
				// allowed
			default:
				return false
			}
		} else {
			return false
		}
	}
	scopeType := m.EffectiveScopeType()
	if len(f.ScopeTypes) > 0 {
		allowed := false
		for _, candidate := range f.ScopeTypes {
			if candidate == scopeType {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	switch scopeType {
	case domain.ScopePersonal:
		// Personal/global memories are shared across connected agents.
	case domain.ScopeProject:
		if f.ProjectID == "" || m.ProjectID != f.ProjectID {
			return false
		}
	case domain.ScopeAgentPrivate:
		if f.AgentID == "" || m.AgentID != f.AgentID {
			return false
		}
	default:
		return false
	}
	if f.AsOf != nil {
		at := f.AsOf.UTC()
		if m.ValidUntil != nil && m.ValidUntil.Before(at) {
			return false
		}
		if m.ValidFrom != nil && m.ValidFrom.After(at) {
			return false
		}
	}
	if len(f.CognitiveTypes) > 0 && !containsCT(f.CognitiveTypes, m.CognitiveType) {
		return false
	}
	if len(f.ContentCategories) > 0 && !containsCC(f.ContentCategories, m.ContentCategory) {
		return false
	}
	return true
}

func containsCT(list []domain.CognitiveType, v domain.CognitiveType) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func containsCC(list []domain.ContentCategory, v domain.ContentCategory) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// rrfFuse merges multiple route result sets using Reciprocal Rank Fusion
// (docs 07 §8). A memory recalled by multiple routes accumulates score.
func rrfFuse(routeSets ...[]domain.SearchResult) []domain.SearchResult {
	const k = 60.0
	score := make(map[string]float64)
	order := make(map[string]*domain.SearchResult)

	// Track global order of first appearance for stable sorting.
	var keys []string

	for _, route := range routeSets {
		for rank, r := range route {
			id := r.Memory.ID.String()
			score[id] += 1.0 / (k + float64(rank+1))
			if existing, ok := order[id]; ok {
				// Merge matched routes, keeping the strongest raw similarity so
				// re-rankers have a meaningful absolute signal.
				existing.MatchedRoutes = mergeRoutes(existing.MatchedRoutes, r.MatchedRoutes)
				existing.RelevanceScore += r.RelevanceScore
				if r.RawSimilarity > existing.RawSimilarity {
					existing.RawSimilarity = r.RawSimilarity
				}
			} else {
				cp := r
				order[id] = &cp
				keys = append(keys, id)
			}
		}
	}

	out := make([]domain.SearchResult, 0, len(order))
	for _, id := range keys {
		r := order[id]
		r.RelevanceScore = score[id]
		out = append(out, *r)
	}

	sort.SliceStable(out, func(i, j int) bool {
		return out[i].RelevanceScore > out[j].RelevanceScore
	})
	return out
}

func mergeRoutes(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range append(append([]string{}, a...), b...) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// dedupe removes memories with identical normalized content, keeping the
// highest-ranked instance (docs 07 §10).
func dedupe(results []domain.SearchResult) []domain.SearchResult {
	seen := make(map[string]bool)
	var out []domain.SearchResult
	for _, r := range results {
		key := strings.ToLower(strings.Join(strings.Fields(r.Memory.NormalizedContent), " "))
		if key == "" {
			key = r.Memory.ID.String()
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

// assemble builds a ContextBundle respecting the token budget (docs 07 §11, §12).
func (s *RetrievalService) assemble(query string, results []domain.SearchResult, tokenBudget int) *domain.ContextBundle {
	if tokenBudget <= 0 {
		tokenBudget = 3000
	}

	items := make([]domain.ContextItem, 0, len(results))
	estimated := 0
	truncated := false
	routes := map[string]bool{}

	for _, r := range results {
		item := domain.ContextItem{
			MemoryID:        r.Memory.ID.String(),
			Content:         r.Memory.Content,
			CognitiveType:   r.Memory.CognitiveType,
			ContentCategory: r.Memory.ContentCategory,
			Confidence:      r.Memory.Confidence,
			Importance:      r.Memory.Importance,
			RelevanceScore:  r.RelevanceScore,
			RawSimilarity:   r.RawSimilarity,
			ValidFrom:       r.Memory.ValidFrom,
			ValidUntil:      r.Memory.ValidUntil,
			Provenance:      []domain.Provenance{},
		}
		for _, route := range r.MatchedRoutes {
			routes[route] = true
		}

		cost := estimateTokens(item.Content)
		if estimated+cost > tokenBudget {
			truncated = true
			break
		}
		items = append(items, item)
		estimated += cost
	}

	routeList := make([]string, 0, len(routes))
	for r := range routes {
		routeList = append(routeList, r)
	}
	sort.Strings(routeList)

	return &domain.ContextBundle{
		RequestID: newRequestID(),
		Items:     items,
		Meta: domain.ContextMeta{
			TokenBudget:     tokenBudget,
			EstimatedTokens: estimated,
			RetrievalRoutes: routeList,
			Truncated:       truncated,
		},
	}
}

// newRequestID returns a unique request identifier for a ContextBundle.
func newRequestID() string { return UUID().String() }

// SearchByEntity returns memories linked to a given entity (docs 07 §6.4).
func (s *RetrievalService) SearchByEntity(ctx context.Context, entityID domain.ID, scope Scope, limit int) ([]domain.SearchResult, error) {
	if limit <= 0 {
		limit = 20
	}

	// Apply visibility before the caller's limit. Limiting linked IDs first can
	// let newer memories from other projects/agents crowd out visible results.
	ids, err := s.store.Relations().ListEntityMemories(ctx, entityID, int(^uint(0)>>1))
	if err != nil {
		return nil, err
	}
	filter := domain.SearchFilter{AgentID: scope.AgentID, ProjectID: scope.ProjectID}
	var out []domain.SearchResult
	for _, id := range ids {
		m, err := s.store.Memories().Get(ctx, id)
		if err != nil {
			continue
		}
		if !matchesFilter(m, filter) {
			continue
		}
		out = append(out, domain.SearchResult{
			Memory:         m,
			RelevanceScore: 1.0,
			MatchedRoutes:  []string{"entity"},
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func estimateTokens(s string) int {
	runes := []rune(s)
	cjk := 0
	ascii := 0
	for _, r := range runes {
		if r > 127 {
			cjk++
		} else {
			ascii++
		}
	}
	// Rough: 1 CJK char ≈ 1 token; 4 ASCII chars ≈ 1 token.
	tokens := cjk + (ascii+3)/4
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}
