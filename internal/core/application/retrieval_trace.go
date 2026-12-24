package application

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"hippora/internal/core/domain"
)

// RetrievalTrace is the content-free decision record of one Core retrieval
// call (RET-006). It records which routes ran, how many candidates each
// produced, what was filtered (count + reason, never content), what fusion
// and reranking did, and the final selected IDs — but never the query text or
// any Memory content.
type RetrievalTrace struct {
	RequestID       string         `json:"request_id,omitempty"`
	QueryHash       string         `json:"query_hash"`
	Scopes          []domain.Scope `json:"scopes"`
	RouteNames      []string       `json:"route_names"`
	RouteCandidates map[string]int `json:"route_candidates,omitempty"` // route -> candidates returned
	RouteAccepted   map[string]int `json:"route_accepted,omitempty"`   // route -> after scope/lifecycle filter

	Intent       string `json:"intent,omitempty"`        // why|when|entity|general (only when intent weighting on)
	IntentSource string `json:"intent_source,omitempty"` // auto|override

	Filtered       int            `json:"filtered"`                 // candidates dropped by safety/lifecycle filters
	FilterReasons  map[string]int `json:"filter_reasons,omitempty"` // reason -> count
	FusedCount     int            `json:"fused_count"`
	FusedIDs       []string       `json:"fused_ids,omitempty"` // top candidate IDs after RRF, before graph/rerank
	GraphExpansion int            `json:"graph_expansion"`     // extra items added by graph expansion

	Reranked        bool     `json:"reranked"`
	RerankInputIDs  []string `json:"rerank_input_ids,omitempty"`
	RerankOutputIDs []string `json:"rerank_output_ids,omitempty"`
	RerankChanged   int      `json:"rerank_changed"`

	SelectedIDs     []string  `json:"selected_ids,omitempty"` // final top-K (after rerank)
	TokenBudget     int       `json:"token_budget"`
	EstimatedTokens int       `json:"estimated_tokens"`
	Truncated       bool      `json:"truncated"`
	LatencyMS       int64     `json:"latency_ms"`
	CreatedAt       time.Time `json:"created_at"`
}

// HashQuery returns a stable short hash of the query text so traces can be
// correlated without persisting the (possibly private) query itself.
func HashQuery(query string) string {
	sum := sha256.Sum256([]byte(query))
	return hex.EncodeToString(sum[:8])
}

type traceBuilder struct {
	trace RetrievalTrace
	on    bool
}

func (b *traceBuilder) addFilter(reason string) {
	if !b.on {
		return
	}
	if b.trace.FilterReasons == nil {
		b.trace.FilterReasons = map[string]int{}
	}
	b.trace.Filtered++
	b.trace.FilterReasons[reason]++
}

func (b *traceBuilder) setRoute(route string, returned, accepted int) {
	if !b.on {
		return
	}
	b.trace.RouteCandidates[route] = returned
	b.trace.RouteAccepted[route] = accepted
}
