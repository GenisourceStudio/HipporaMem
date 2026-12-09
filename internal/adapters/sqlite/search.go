package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"hippora/internal/domain"
)

// Search implements keyword retrieval over the FTS5 trigram index, with a
// bigram fallback for short CJK queries (2 characters) that the trigram
// tokenizer cannot match. Scope and lifecycle filtering are applied directly
// in SQL so unauthorized/deleted records never enter the candidate set
// (docs 07 §5).
func (r *memoryRepo) Search(ctx context.Context, query string, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error) {
	if limit <= 0 {
		limit = 20
	}
	query = strings.TrimSpace(query)

	// Exact route: a query that is exactly a memory ID resolves directly.
	if m, err := r.Get(ctx, domain.ID(query)); err == nil && matchesSearchFilter(m, filter) {
		return []domain.SearchResult{{
			Memory:         m,
			RelevanceScore: 1.0,
			MatchedRoutes:  []string{"exact"},
		}}, nil
	}

	ftsQuery := toFTSQuery(query)
	if ftsQuery == "" {
		// No FTS-usable terms (e.g. only short CJK substrings): fall back to
		// bigram substring matching.
		return r.searchBigram(ctx, query, filter, limit)
	}

	return r.searchFTS(ctx, ftsQuery, filter, limit)
}

// searchFTS runs an FTS5 MATCH query joined against the canonical memories
// table with scope + lifecycle filters.
func (r *memoryRepo) searchFTS(ctx context.Context, ftsQuery string, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error) {
	where, filterArgs := buildFilter(filter)
	// The MATCH placeholder comes first in the SQL, before the filter clauses.
	args := append([]any{ftsQuery}, filterArgs...)
	args = append(args, limit)

	query := `
		SELECT m.id, m.scope_type, m.agent_id, m.project_id,
			m.cognitive_type, m.content_category, m.content, m.normalized_content,
			m.confidence, m.importance, m.status, m.valid_from, m.valid_until,
			m.created_at, m.updated_at, m.last_accessed_at, m.access_count,
			m.current_version, m.metadata_json,
			rank AS score
		FROM memories_fts
		JOIN memories m ON m.id = memories_fts.memory_id
		WHERE memories_fts MATCH ? ` + where + `
		ORDER BY score, m.importance DESC
		LIMIT ?`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("fts search: %w", err)
	}
	defer rows.Close()
	return collectResults(rows, "keyword")
}

// searchBigram handles 2-character CJK queries by generating a LIKE-based
// match over the content column. This is a Stage 0 fallback documented in
// docs 06 §6.2.
func (r *memoryRepo) searchBigram(ctx context.Context, query string, filter domain.SearchFilter, limit int) ([]domain.SearchResult, error) {
	where, filterArgs := buildFilter(filter)

	// Match the exact substring (bigram) case-insensitively. The two LIKE
	// placeholders come before the filter clauses in the SQL.
	cond := `(m.normalized_content LIKE ? OR m.content LIKE ?)`
	like := "%" + query + "%"
	args := []any{like, like}
	args = append(args, filterArgs...)
	args = append(args, limit)

	sqlQuery := `
		SELECT m.id, m.scope_type, m.agent_id, m.project_id,
			m.cognitive_type, m.content_category, m.content, m.normalized_content,
			m.confidence, m.importance, m.status, m.valid_from, m.valid_until,
			m.created_at, m.updated_at, m.last_accessed_at, m.access_count,
			m.current_version, m.metadata_json,
			0.0 AS score
		FROM memories m
		WHERE ` + cond + where + `
		ORDER BY m.importance DESC
		LIMIT ?`

	rows, err := r.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("bigram search: %w", err)
	}
	defer rows.Close()
	return collectResults(rows, "keyword")
}

// buildFilter constructs the WHERE clauses for scope + lifecycle filtering.
// It always excludes deleted memories (docs 08 §12). Returns the " AND ..."
// suffix (without leading WHERE) and the argument slice.
func buildFilter(filter domain.SearchFilter) (string, []any) {
	var clauses []string
	var args []any

	// Lifecycle: default search returns only "current" states (active,
	// candidate, pending_review). Historical/invalid states (superseded,
	// expired, rejected, archived) are excluded unless IncludeArchived, which
	// also brings back archived/superseded/expired. deleted is always excluded
	// (terminal, docs 08 §4, §12).
	if filter.IncludeArchived {
		clauses = append(clauses, "m.status IN (?,?,?,?,?,?)")
		args = append(args,
			string(domain.StatusActive),
			string(domain.StatusCandidate),
			string(domain.StatusPendingReview),
			string(domain.StatusArchived),
			string(domain.StatusSuperseded),
			string(domain.StatusExpired),
		)
	} else {
		clauses = append(clauses, "m.status IN (?,?,?)")
		args = append(args,
			string(domain.StatusActive),
			string(domain.StatusCandidate),
			string(domain.StatusPendingReview),
		)
	}

	visibility, visibilityArgs := buildVisibilityFilter(filter)
	clauses = append(clauses, visibility)
	args = append(args, visibilityArgs...)

	// Temporal validity: exclude memories whose factual validity window has
	// expired relative to as_of (or now) (docs 07 §6.5).
	asOf := "datetime('now')"
	if filter.AsOf != nil {
		asOf = "?"
		value := filter.AsOf.UTC().Format(timeRFC3339Nano)
		// The validity window uses the same timestamp in two SQL predicates.
		args = append(args, value, value)
	}
	clauses = append(clauses, "(m.valid_until IS NULL OR m.valid_until >= "+asOf+")")
	clauses = append(clauses, "(m.valid_from IS NULL OR m.valid_from <= "+asOf+")")

	if len(filter.CognitiveTypes) > 0 {
		placeholders := make([]string, len(filter.CognitiveTypes))
		for i, ct := range filter.CognitiveTypes {
			placeholders[i] = "?"
			args = append(args, string(ct))
		}
		clauses = append(clauses, "m.cognitive_type IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(filter.ContentCategories) > 0 {
		placeholders := make([]string, len(filter.ContentCategories))
		for i, cc := range filter.ContentCategories {
			placeholders[i] = "?"
			args = append(args, string(cc))
		}
		clauses = append(clauses, "m.content_category IN ("+strings.Join(placeholders, ",")+")")
	}

	if len(clauses) == 0 {
		return "", args
	}
	return " AND " + strings.Join(clauses, " AND "), args
}

// collectResults scans rows into SearchResults.
func collectResults(rows *sql.Rows, route string) ([]domain.SearchResult, error) {
	var out []domain.SearchResult
	for rows.Next() {
		var m domain.Memory
		var id, scopeType, agentID, projectID string
		var ct, cc, status string
		var validFrom, validUntil, lastAccessed sql.NullString
		var createdAt, updatedAt string
		var metaJSON []byte
		var score float64

		if err := rows.Scan(
			&id, &scopeType, &agentID, &projectID,
			&ct, &cc, &m.Content, &m.NormalizedContent,
			&m.Confidence, &m.Importance, &status, &validFrom, &validUntil,
			&createdAt, &updatedAt, &lastAccessed, &m.AccessCount,
			&m.CurrentVersion, &metaJSON, &score,
		); err != nil {
			return nil, fmt.Errorf("scan search result: %w", err)
		}

		m.ID = domain.ID(id)
		m.ScopeType = domain.ScopeType(scopeType)
		m.AgentID = agentID
		m.ProjectID = projectID
		m.CognitiveType = domain.CognitiveType(ct)
		m.ContentCategory = domain.ContentCategory(cc)
		m.Status = domain.LifecycleStatus(status)
		m.ValidFrom = parseTime(validFrom.String)
		m.ValidUntil = parseTime(validUntil.String)
		m.LastAccessedAt = parseTime(lastAccessed.String)
		if t := parseTime(createdAt); t != nil {
			m.CreatedAt = *t
		}
		if t := parseTime(updatedAt); t != nil {
			m.UpdatedAt = *t
		}
		m.Metadata, _ = unmarshalMetadata(metaJSON)

		// Convert FTS5 rank (lower = better, near-zero negative) into a
		// relevance score in (0,1] where higher is better. Guard against the
		// degenerate case score == 1.0 (would yield +Inf).
		relevance := 1.0 / (1.0 - score)
		if relevance > 1.0 || relevance < 0.0 {
			relevance = 1.0
		}

		out = append(out, domain.SearchResult{
			Memory:         &m,
			RelevanceScore: relevance,
			MatchedRoutes:  []string{route},
		})
	}
	return out, rows.Err()
}

// ftsStopWords are English function words that carry no retrieval signal but
// dominate bm25 ranking when OR-ed into an FTS query (every sentence contains
// "a", "the", "did", ...). Dropping them keeps conversational datasets (e.g.
// LoCoMo) from flooding the candidate set with filler turns.
var ftsStopWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true,
	"is": true, "are": true, "was": true, "were": true, "be": true, "been": true,
	"do": true, "does": true, "did": true, "has": true, "have": true, "had": true,
	"what": true, "when": true, "where": true, "who": true, "whom": true,
	"why": true, "how": true, "which": true, "that": true, "this": true,
	"to": true, "of": true, "in": true, "on": true, "at": true, "for": true,
	"with": true, "by": true, "from": true, "as": true, "it": true, "its": true,
	"he": true, "she": true, "they": true, "them": true, "his": true, "her": true,
	"their": true, "we": true, "you": true, "i": true, "me": true, "my": true,
	"not": true, "no": true, "so": true, "if": true, "then": true, "than": true,
	"there": true, "here": true, "about": true, "into": true, "over": true,
	"would": true, "could": true, "should": true, "will": true, "can": true,
	"may": true, "might": true, "must": true, "any": true, "some": true,
}

// toFTSQuery converts a user query into an FTS5 MATCH expression. It splits
// the query into whitespace-separated terms, drops function words, and ORs the
// remainder so mixed ASCII+CJK queries still recall broadly. Returns "" when no
// usable term exists (e.g. only short CJK substrings the trigram tokenizer
// cannot match).
func toFTSQuery(query string) string {
	fields := strings.Fields(strings.TrimSpace(query))
	if len(fields) == 0 {
		return ""
	}

	var terms []string
	for _, f := range fields {
		lower := strings.ToLower(f)
		if ftsStopWords[lower] {
			continue
		}
		if isASCII(f) {
			// Single ASCII characters are as noisy as stop words.
			if len(f) < 2 {
				continue
			}
			terms = append(terms, quoteFTS(f))
			continue
		}
		// CJK token: usable only if >= 3 runes (trigram minimum).
		if len([]rune(f)) >= 3 {
			terms = append(terms, quoteFTS(f))
		}
	}
	if len(terms) == 0 {
		return ""
	}
	return strings.Join(terms, " OR ")
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// quoteFTS wraps a phrase in double quotes for FTS5 phrase matching, escaping
// any internal quotes.
func quoteFTS(s string) string {
	s = strings.ReplaceAll(s, `"`, `""`)
	return `"` + s + `"`
}



func buildVisibilityFilter(filter domain.SearchFilter) (string, []any) {
	parts := make([]string, 0, 3)
	args := make([]any, 0, 5)

	if len(filter.ScopeTypes) > 0 {
		for _, scopeType := range filter.ScopeTypes {
			switch scopeType {
			case domain.ScopePersonal:
				parts = append(parts, "m.scope_type = ?")
				args = append(args, string(domain.ScopePersonal))
			case domain.ScopeProject:
				if filter.ProjectID != "" {
					parts = append(parts, "(m.scope_type = ? AND m.project_id = ?)")
					args = append(args, string(domain.ScopeProject), filter.ProjectID)
				}
			case domain.ScopeAgentPrivate:
				if filter.AgentID != "" {
					parts = append(parts, "(m.scope_type = ? AND m.agent_id = ?)")
					args = append(args, string(domain.ScopeAgentPrivate), filter.AgentID)
				}
			}
		}
		if len(parts) == 0 {
			return "(1 = 0)", nil
		}
		return "(" + strings.Join(parts, " OR ") + ")", args
	}

	// Normal retrieval visibility: global, current project, and caller's private scope.
	parts = append(parts, "m.scope_type = ?")
	args = append(args, string(domain.ScopePersonal))
	if filter.ProjectID != "" {
		parts = append(parts, "(m.scope_type = ? AND m.project_id = ?)")
		args = append(args, string(domain.ScopeProject), filter.ProjectID)
	}
	if filter.AgentID != "" {
		parts = append(parts, "(m.scope_type = ? AND m.agent_id = ?)")
		args = append(args, string(domain.ScopeAgentPrivate), filter.AgentID)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

func visibleToContext(m *domain.Memory, filter domain.SearchFilter) bool {
	if m == nil {
		return false
	}
	scopeType := memoryScopeType(m.ScopeType, m.ProjectID)
	if len(filter.ScopeTypes) > 0 {
		allowed := false
		for _, candidate := range filter.ScopeTypes {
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
		return true
	case domain.ScopeProject:
		return filter.ProjectID != "" && m.ProjectID == filter.ProjectID
	case domain.ScopeAgentPrivate:
		return filter.AgentID != "" && m.AgentID == filter.AgentID
	default:
		return false
	}
}

// matchesSearchFilter applies the same scope, lifecycle, classification and
// temporal constraints as buildFilter to the exact-ID retrieval route.
func matchesSearchFilter(m *domain.Memory, filter domain.SearchFilter) bool {
	if m == nil {
		return false
	}
	if filter.IncludeArchived {
		if m.Status != domain.StatusActive && m.Status != domain.StatusCandidate &&
			m.Status != domain.StatusPendingReview && m.Status != domain.StatusArchived &&
			m.Status != domain.StatusSuperseded && m.Status != domain.StatusExpired {
			return false
		}
	} else if m.Status != domain.StatusActive && m.Status != domain.StatusCandidate &&
		m.Status != domain.StatusPendingReview {
		return false
	}
	if !visibleToContext(m, filter) {
		return false
	}
	if filter.AsOf != nil {
		at := filter.AsOf.UTC()
		if m.ValidUntil != nil && m.ValidUntil.Before(at) {
			return false
		}
		if m.ValidFrom != nil && m.ValidFrom.After(at) {
			return false
		}
	}
	if len(filter.CognitiveTypes) > 0 {
		found := false
		for _, value := range filter.CognitiveTypes {
			if m.CognitiveType == value { found = true; break }
		}
		if !found { return false }
	}
	if len(filter.ContentCategories) > 0 {
		found := false
		for _, value := range filter.ContentCategories {
			if m.ContentCategory == value { found = true; break }
		}
		if !found { return false }
	}
	return true
}
