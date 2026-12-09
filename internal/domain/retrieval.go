package domain

import "time"

// SearchFilter constrains a memory search (docs 07 §4).
type SearchFilter struct {
	CognitiveTypes    []CognitiveType
	ContentCategories []ContentCategory
	IncludeArchived   bool
	AsOf              *time.Time
	// AgentID and ProjectID describe the requesting agent context. They do not
	// identify the memory owner: matching global, project, and agent-private
	// memories are combined by the storage adapter.
	AgentID           string
	ProjectID         string
	// ScopeTypes optionally narrows recall to specific memory visibility types.
	// Empty means normal agent-context visibility (personal + project + private).
	ScopeTypes        []ScopeType
}

// SearchResult is a single retrieved memory with its match metadata.
type SearchResult struct {
	Memory         *Memory
	RelevanceScore float64
	// RawSimilarity keeps the best per-route similarity (e.g. cosine from the
	// vector route) BEFORE RRF fusion. RRF scores are rank-based and clustered
	// tightly, so callers that need an absolute relevance signal (re-ranking,
	// thresholding) should use this instead (docs 18 §10.4).
	RawSimilarity float64
	// MatchedRoutes lists which retrieval routes recalled this memory
	// (exact, keyword, vector).
	MatchedRoutes []string
}

// ContextItem is one entry in an assembled Context Bundle (docs 07 §11).
type ContextItem struct {
	MemoryID        string          `json:"memory_id"`
	Content         string          `json:"content"`
	CognitiveType   CognitiveType   `json:"cognitive_type"`
	ContentCategory ContentCategory `json:"content_category"`
	Confidence      float64         `json:"confidence"`
	Importance      float64         `json:"importance"`
	RelevanceScore  float64         `json:"relevance_score"`
	RawSimilarity   float64         `json:"raw_similarity,omitempty"`
	ValidFrom       *time.Time      `json:"valid_from"`
	ValidUntil      *time.Time      `json:"valid_until"`
	Provenance      []Provenance    `json:"provenance"`
}

// Provenance points at a memory's source (docs 07 §11, docs 13 §6).
type Provenance struct {
	SourceID   string `json:"source_id"`
	SourceType string `json:"source_type"`
}

// ContextBundle is the structured result returned to an agent (docs 07 §11).
type ContextBundle struct {
	RequestID string        `json:"request_id"`
	Items     []ContextItem `json:"items"`
	Meta      ContextMeta   `json:"meta"`
}

// ContextMeta carries budget/route accounting for a ContextBundle.
type ContextMeta struct {
	TokenBudget     int      `json:"token_budget"`
	EstimatedTokens int      `json:"estimated_tokens"`
	RetrievalRoutes []string `json:"retrieval_routes"`
	Truncated       bool     `json:"truncated"`
}
