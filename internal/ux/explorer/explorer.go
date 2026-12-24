// Package explorer implements read-only browsing of Core canonical data
// (UX-001 Memory Inspector / UX-002 Memory Explorer). It deliberately works
// only through sqlitecore.OpenReadOnly and the existing read-only export
// helpers, so an explorer process can never modify a Core database.
package explorer

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
	"hippora/internal/ux"
)

const (
	// DefaultContentChars keeps list/explorer output bounded unless the caller
	// explicitly opts into full Memory bodies.
	DefaultContentChars = 120
	MaxLimit            = 500
	maxEntitySamples    = 100
)

// Filter selects and pages Core Memories. Empty fields mean "no filter".
// ContentChars follows ux.TruncateContent semantics: 0 omits content, negative
// keeps the full body.
type Filter struct {
	Type           string
	ScopeType      string
	ScopeID        string
	Status         string
	Tag            string
	Entity         string
	IncludeDeleted bool
	Limit          int
	Offset         int
	ContentChars   int
}

// ScopeView is the JSON representation of a Core scope.
type ScopeView struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
}

// MemoryView is a bounded, JSON-safe projection of domain.Memory. System-time
// fields are emitted as RFC3339 strings and content is truncated by default.
type MemoryView struct {
	ID               string    `json:"id"`
	Type             string    `json:"type"`
	Status           string    `json:"status"`
	Scope            ScopeView `json:"scope"`
	Content          string    `json:"content,omitempty"`
	ContentTruncated bool      `json:"content_truncated"`
	Importance       float64   `json:"importance"`
	Confidence       float64   `json:"confidence"`
	Tags             []string  `json:"tags,omitempty"`
	Entities         []string  `json:"entities,omitempty"`
	SourceRefs       []string  `json:"source_refs,omitempty"`
	CreatedAt        string    `json:"created_at"`
	UpdatedAt        string    `json:"updated_at"`
	ValidFrom        *string   `json:"valid_from,omitempty"`
	ValidUntil       *string   `json:"valid_until,omitempty"`
}

// ScopeSummary is an informational count of Memories in one scope.
type ScopeSummary struct {
	Type  string `json:"type"`
	ID    string `json:"id,omitempty"`
	Count int    `json:"count"`
}

// RelationView is a bounded projection of a canonical Memory relation.
type RelationView struct {
	ID     string  `json:"id"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	Type   string  `json:"type"`
	Weight float64 `json:"weight"`
}

// Page is the result of a paginated browse. Scopes/Entities/Relations are
// informational summaries over the whole store (before paging) so callers can
// navigate without loading unbounded Memory bodies.
type Page struct {
	Total           int            `json:"total"`
	Returned        int            `json:"returned"`
	Limit           int            `json:"limit"`
	Offset          int            `json:"offset"`
	NextOffset      int            `json:"next_offset"`
	Items           []MemoryView   `json:"items"`
	Scopes          []ScopeSummary `json:"scopes"`
	Entities        []string       `json:"entities"`
	Relations       int            `json:"relations"`
	RelationSamples []RelationView `json:"relation_samples,omitempty"`
}

// ParseScope parses "personal", "project:<id>" or "agent_private:<id>".
func ParseScope(value string) (domain.Scope, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return domain.Scope{}, fmt.Errorf("scope is required")
	}
	parts := strings.SplitN(value, ":", 2)
	scope := domain.Scope{Type: domain.ScopeType(parts[0])}
	if len(parts) == 2 {
		scope.ID = strings.TrimSpace(parts[1])
	}
	if err := scope.Validate(); err != nil {
		return domain.Scope{}, err
	}
	return scope, nil
}

// AllScopes returns every distinct scope present in the Core store. It is used
// as the default visible-scope set for search/debug commands so that a caller
// does not silently hide project or agent-private Memories.
func AllScopes(ctx context.Context, store *sqlitecore.Store) ([]domain.Scope, error) {
	memories, err := loadMemories(ctx, store, false)
	if err != nil {
		return nil, err
	}
	return scopesFromMemories(memories), nil
}

func scopesFromMemories(memories []domain.Memory) []domain.Scope {
	seen := map[domain.Scope]bool{}
	for _, m := range memories {
		seen[m.Scope] = true
	}
	out := make([]domain.Scope, 0, len(seen))
	for scope := range seen {
		out = append(out, scope)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type == out[j].Type {
			return out[i].ID < out[j].ID
		}
		return out[i].Type < out[j].Type
	})
	return out
}

func loadMemories(ctx context.Context, store *sqlitecore.Store, includeDeleted bool) ([]domain.Memory, error) {
	if store == nil {
		return nil, fmt.Errorf("core store is required")
	}
	out := make([]domain.Memory, 0)
	var after domain.MemoryID
	for {
		batch, err := sqlitecore.ExportMemories(ctx, store, after, 500, includeDeleted)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		out = append(out, batch...)
		after = batch[len(batch)-1].ID
		if len(batch) < 500 {
			break
		}
	}
	return out, nil
}

// Browse lists Core Memories with client-side filters and deterministic
// ID ordering. Only the requested page is projected into JSON, and content is
// bounded by Filter.ContentChars.
func Browse(ctx context.Context, store *sqlitecore.Store, f Filter) (Page, error) {
	all, err := loadMemories(ctx, store, f.IncludeDeleted)
	if err != nil {
		return Page{}, err
	}
	relations, err := sqlitecore.ExportRelations(ctx, store)
	if err != nil {
		return Page{}, err
	}

	limit, offset := normalizePaging(f.Limit, f.Offset)
	matched := make([]domain.Memory, 0, len(all))
	for _, m := range all {
		if !matches(m, f) {
			continue
		}
		matched = append(matched, m)
	}

	page := Page{
		Limit:           limit,
		Offset:          offset,
		Total:           len(matched),
		NextOffset:      -1,
		Items:           make([]MemoryView, 0),
		Scopes:          scopeSummaries(all),
		Entities:        entitySamples(all),
		Relations:       len(relations),
		RelationSamples: make([]RelationView, 0),
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	if offset < len(matched) {
		for _, m := range matched[offset:end] {
			page.Items = append(page.Items, memoryView(m, f.ContentChars))
		}
	}
	page.Returned = len(page.Items)
	if end < len(matched) {
		page.NextOffset = end
	}
	// Relation samples are intentionally small and never carry Memory content.
	for i, r := range relations {
		if i >= 10 {
			break
		}
		page.RelationSamples = append(page.RelationSamples, RelationView{
			ID: string(r.ID), From: string(r.From), To: string(r.To), Type: string(r.Type), Weight: r.Weight,
		})
	}
	return page, nil
}

// Get returns one Core Memory by stable ID. It never reads raw session data.
func Get(ctx context.Context, store *sqlitecore.Store, id string, contentChars int) (MemoryView, error) {
	if store == nil {
		return MemoryView{}, fmt.Errorf("core store is required")
	}
	if strings.TrimSpace(id) == "" {
		return MemoryView{}, fmt.Errorf("memory id is required")
	}
	m, err := store.GetMemory(ctx, domain.MemoryID(id))
	if err != nil {
		return MemoryView{}, err
	}
	return memoryView(m, contentChars), nil
}

// Search runs read-only FTS over Core Memories. When scopes is empty the
// caller's whole visible scope set is not assumed: an explicit error is
// returned so one scope cannot accidentally be widened by a default.
func Search(ctx context.Context, store *sqlitecore.Store, query string, scopes []domain.Scope, limit, contentChars int, includeArchived bool) ([]MemoryView, error) {
	if store == nil {
		return nil, fmt.Errorf("core store is required")
	}
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("search query is required")
	}
	if len(scopes) == 0 {
		return nil, fmt.Errorf("at least one visible scope is required")
	}
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return nil, fmt.Errorf("invalid visible scope: %w", err)
		}
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	mems, err := store.SearchMemories(ctx, domain.MemorySearchRequest{
		Query: query, VisibleScopes: scopes, IncludeArchived: includeArchived, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]MemoryView, 0, len(mems))
	for _, m := range mems {
		out = append(out, memoryView(m, contentChars))
	}
	return out, nil
}

func normalizePaging(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 20
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func matches(m domain.Memory, f Filter) bool {
	if f.Type != "" && !strings.EqualFold(m.Type, f.Type) {
		return false
	}
	if f.Status != "" && !strings.EqualFold(string(m.Status), f.Status) {
		return false
	}
	if f.ScopeType != "" && !strings.EqualFold(string(m.Scope.Type), f.ScopeType) {
		return false
	}
	if f.ScopeID != "" && m.Scope.ID != f.ScopeID {
		return false
	}
	if f.Tag != "" && !containsFold(m.Tags, f.Tag) {
		return false
	}
	if f.Entity != "" && !containsFold(m.Entities, f.Entity) {
		return false
	}
	return true
}

func containsFold(values []string, needle string) bool {
	for _, v := range values {
		if strings.Contains(strings.ToLower(v), strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

func scopeSummaries(memories []domain.Memory) []ScopeSummary {
	counts := map[domain.Scope]int{}
	for _, m := range memories {
		counts[m.Scope]++
	}
	out := make([]ScopeSummary, 0, len(counts))
	for scope, count := range counts {
		out = append(out, ScopeSummary{Type: string(scope.Type), ID: scope.ID, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type == out[j].Type {
			return out[i].ID < out[j].ID
		}
		return out[i].Type < out[j].Type
	})
	return out
}

func entitySamples(memories []domain.Memory) []string {
	seen := map[string]bool{}
	for _, m := range memories {
		for _, entity := range m.Entities {
			entity = strings.TrimSpace(entity)
			if entity != "" {
				seen[entity] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for entity := range seen {
		out = append(out, entity)
	}
	sort.Strings(out)
	if len(out) > maxEntitySamples {
		out = out[:maxEntitySamples]
	}
	return out
}

func memoryView(m domain.Memory, contentChars int) MemoryView {
	content, truncated := ux.TruncateContent(m.Content, contentChars)
	view := MemoryView{
		ID: string(m.ID), Type: m.Type, Status: string(m.Status),
		Scope:   ScopeView{Type: string(m.Scope.Type), ID: m.Scope.ID},
		Content: content, ContentTruncated: truncated,
		Importance: m.Importance, Confidence: m.Confidence,
		Tags: append([]string(nil), m.Tags...), Entities: append([]string(nil), m.Entities...),
		SourceRefs: append([]string(nil), m.CanonicalSourceRefs()...),
		CreatedAt:  formatTime(m.CreatedAt), UpdatedAt: formatTime(m.UpdatedAt),
		ValidFrom: formatTimePtr(m.ValidFrom), ValidUntil: formatTimePtr(m.ValidUntil),
	}
	return view
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	value := formatTime(*t)
	return &value
}
