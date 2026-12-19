package sqlitecore

import (
	"context"
	"fmt"
	"strings"

	"hippora/internal/core/domain"
)

func (r *memoryRepository) SearchMemories(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	query := strings.TrimSpace(request.Query)
	if query == "" { return []domain.Memory{}, nil }
	ftsQuery := buildFTSQuery(query)
	if ftsQuery == "" { return []domain.Memory{}, nil }

	scopeClause, scopeArgs, err := visibleScopeClause(request.VisibleScopes)
	if err != nil { return nil, err }
	if scopeClause == "" { return []domain.Memory{}, nil }

	limit := request.Limit
	if limit <= 0 { limit = 20 }
	statusClause := "m.status = ?"
	statusArgs := []any{string(domain.MemoryActive)}
	if request.IncludeArchived {
		statusClause = "m.status IN (?,?)"
		statusArgs = []any{string(domain.MemoryActive), string(domain.MemoryArchived)}
	}

	querySQL := `SELECT m.id, m.memory_type, m.content, m.scope_type, m.scope_id,
		m.importance, m.confidence, m.status, m.tags_json, m.entities_json, m.metadata_json,
		m.source_ref, m.source_refs_json, m.access_count, m.last_accessed_at, m.valid_from, m.valid_until, m.source_record_id, m.created_at, m.updated_at, m.deleted_at
		FROM memory_fts
		JOIN memories m ON m.id = memory_fts.memory_id
		WHERE memory_fts MATCH ? AND (` + scopeClause + `) AND ` + statusClause + `
		ORDER BY bm25(memory_fts, 0.0, 1.0, 0.5, 0.5) ASC,
			m.importance DESC, m.updated_at DESC
		LIMIT ?`
	args := []any{ftsQuery}
	args = append(args, scopeArgs...)
	args = append(args, statusArgs...)
	args = append(args, limit)

	rows, err := r.q.QueryContext(ctx, querySQL, args...)
	if err != nil { return nil, fmt.Errorf("search Core memories: %w", err) }
	defer rows.Close()
	out := make([]domain.Memory, 0)
	for rows.Next() {
		memory, err := scanMemory(rows)
		if err != nil { return nil, err }
		out = append(out, memory)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate Core memory search results: %w", err) }
	return out, nil
}

func visibleScopeClause(scopes []domain.Scope) (string, []any, error) {
	clauses := make([]string, 0, len(scopes))
	args := make([]any, 0, len(scopes)*2)
	seen := make(map[string]bool)
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil { return "", nil, fmt.Errorf("invalid visible scope: %w", err) }
		key := string(scope.Type) + "\x00" + scope.ID
		if seen[key] { continue }
		seen[key] = true
		clauses = append(clauses, "(m.scope_type = ? AND m.scope_id = ?)")
		args = append(args, string(scope.Type), scope.ID)
	}
	return strings.Join(clauses, " OR "), args, nil
}

func buildFTSQuery(query string) string {
	terms := strings.Fields(query)
	if len(terms) == 0 { terms = []string{query} }
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" { continue }
		term = strings.ReplaceAll(term, `"`, `""`)
		quoted = append(quoted, `"`+term+`"`)
	}
	return strings.Join(quoted, " OR ")
}


// SearchMemoriesByEntity performs case-insensitive substring matching against
// normalized entity values stored with each Memory.
func (r *memoryRepository) SearchMemoriesByEntity(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return r.searchMemoriesByFacet(ctx, request, "entities_json")
}

// SearchMemoriesByTag performs case-insensitive substring matching against
// normalized tag values stored with each Memory.
func (r *memoryRepository) SearchMemoriesByTag(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return r.searchMemoriesByFacet(ctx, request, "tags_json")
}

func (r *memoryRepository) searchMemoriesByFacet(ctx context.Context, request domain.MemorySearchRequest, column string) ([]domain.Memory, error) {
	query := strings.TrimSpace(request.Query)
	if query == "" { return []domain.Memory{}, nil }
	if column != "entities_json" && column != "tags_json" { return nil, fmt.Errorf("unsupported Memory facet column %q", column) }
	scopeClause, scopeArgs, err := visibleScopeClause(request.VisibleScopes)
	if err != nil { return nil, err }
	if scopeClause == "" { return []domain.Memory{}, nil }
	limit := request.Limit
	if limit <= 0 { limit = 20 }
	statusClause := "m.status = ?"
	statusArgs := []any{string(domain.MemoryActive)}
	if request.IncludeArchived {
		statusClause = "m.status IN (?,?)"
		statusArgs = []any{string(domain.MemoryActive), string(domain.MemoryArchived)}
	}
	querySQL := "SELECT DISTINCT m.id, m.memory_type, m.content, m.scope_type, m.scope_id, " +
		"m.importance, m.confidence, m.status, m.tags_json, m.entities_json, m.metadata_json, " +
		"m.source_ref, m.source_refs_json, m.access_count, m.last_accessed_at, m.valid_from, m.valid_until, m.source_record_id, m.created_at, m.updated_at, m.deleted_at " +
		"FROM memories m JOIN json_each(m." + column + ") facet " +
		"WHERE instr(lower(CAST(facet.value AS TEXT)), lower(?)) > 0 AND (" + scopeClause + ") AND " + statusClause +
		" ORDER BY m.importance DESC, m.updated_at DESC, m.id ASC LIMIT ?"
	args := []any{query}
	args = append(args, scopeArgs...)
	args = append(args, statusArgs...)
	args = append(args, limit)
	return r.queryMemories(ctx, querySQL, args...)
}

// SearchRecentMemories returns recently accessed Memories, falling back to
// UpdatedAt for Memories that have never been accessed.
func (r *memoryRepository) SearchRecentMemories(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	scopeClause, scopeArgs, err := visibleScopeClause(request.VisibleScopes)
	if err != nil { return nil, err }
	if scopeClause == "" { return []domain.Memory{}, nil }
	limit := request.Limit
	if limit <= 0 { limit = 20 }
	statusClause := "m.status = ?"
	statusArgs := []any{string(domain.MemoryActive)}
	if request.IncludeArchived {
		statusClause = "m.status IN (?,?)"
		statusArgs = []any{string(domain.MemoryActive), string(domain.MemoryArchived)}
	}
	querySQL := "SELECT m.id, m.memory_type, m.content, m.scope_type, m.scope_id, " +
		"m.importance, m.confidence, m.status, m.tags_json, m.entities_json, m.metadata_json, " +
		"m.source_ref, m.source_refs_json, m.access_count, m.last_accessed_at, m.valid_from, m.valid_until, m.source_record_id, m.created_at, m.updated_at, m.deleted_at " +
		"FROM memories m WHERE (" + scopeClause + ") AND " + statusClause +
		" ORDER BY COALESCE(m.last_accessed_at, m.updated_at) DESC, m.updated_at DESC, m.id ASC LIMIT ?"
	args := append([]any{}, scopeArgs...)
	args = append(args, statusArgs...)
	args = append(args, limit)
	return r.queryMemories(ctx, querySQL, args...)
}

func (r *memoryRepository) queryMemories(ctx context.Context, query string, args ...any) ([]domain.Memory, error) {
	rows, err := r.q.QueryContext(ctx, query, args...)
	if err != nil { return nil, fmt.Errorf("search Core memories: %w", err) }
	defer rows.Close()
	out := make([]domain.Memory, 0)
	for rows.Next() {
		memory, err := scanMemory(rows)
		if err != nil { return nil, err }
		out = append(out, memory)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate Core memory search results: %w", err) }
	return out, nil
}
