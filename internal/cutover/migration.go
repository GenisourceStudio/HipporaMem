package cutover

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// RUN-003 client migration: this file records the v1 -> v2 request mapping and
// the breaking-change approval record. It is static, code-reviewed evidence and
// a pure translation helper for clients; it does not switch any runtime.

// BreakingChange records an approved breaking change (RUN-003 gate #2).
type BreakingChange struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	ApprovedBy string `json:"approved_by"`
	ApprovedAt string `json:"approved_at"`
	Scope      string `json:"scope"`
	Mitigation string `json:"mitigation"`
}

// BreakingChanges is the explicit approval record. It is the human decision
// artifact required by RUN-003 (authorized 2026-12-18).
var BreakingChanges = []BreakingChange{
	{
		ID: "BC-001", Title: "Legacy HTTP v1 /api/v1/* superseded by Core v2 /api/v2/*",
		ApprovedBy: "user", ApprovedAt: "2026-12-18", Scope: "HTTP v1 surface",
		Mitigation: "v1 routes remain available; migration map in HTTPRoutes; clients move to v2",
	},
	{
		ID: "BC-002", Title: "Legacy MCP hippora_* tools superseded by hippora_core_* tools",
		ApprovedBy: "user", ApprovedAt: "2026-12-18", Scope: "MCP legacy 6 tools",
		Mitigation: "legacy tools stay available in cmd/hippora-mcp; migration map in MCPTools",
	},
}

// HTTPAction is the v1 route -> v2 route/method mapping used by the migration helper.
type HTTPAction struct {
	FromMethod string
	FromPath   string
	ToMethod   string
	ToPath     string
}

// HTTPMigration is the precise client migration table derived from HTTPRoutes.
var HTTPMigration = []HTTPAction{
	{"GET", "/health", "GET", "/health"},
	{"POST", "/api/v1/memories", "POST", "/api/v2/memories"},
	{"GET", "/api/v1/memories/{id}", "GET", "/api/v2/memories/{id}"},
	{"POST", "/api/v1/memories/search", "POST", "/api/v2/recall"},
	{"POST", "/api/v1/context/build", "POST", "/api/v2/recall"},
	{"POST", "/api/v1/events", "POST", "/api/v2/events/ingest"},
}

// TranslateMemorySearchBody renames the legacy search request fields into the
// Core v2 recall request shape. Unknown fields are rejected to avoid silent
// loss. The helper is a convenience for client migration; it is not a server.
func TranslateMemorySearchBody(v1Body []byte) ([]byte, error) {
	var in map[string]json.RawMessage
	if err := json.Unmarshal(v1Body, &in); err != nil {
		return nil, fmt.Errorf("decode legacy search body: %w", err)
	}
	out := map[string]json.RawMessage{}
	allowed := map[string]string{"query": "query", "limit": "top_k", "top_k": "top_k", "include_archived": "include_archived"}
	for k, v := range in {
		dst, ok := allowed[k]
		if !ok {
			return nil, fmt.Errorf("unsupported legacy search field %q", k)
		}
		if _, exists := out[dst]; exists {
			return nil, fmt.Errorf("duplicate target field %q", dst)
		}
		out[dst] = v
	}
	if _, ok := out["query"]; !ok {
		return nil, errors.New("legacy search body requires query")
	}
	return json.Marshal(out)
}

// TranslateEventBody maps a legacy v1 /api/v1/events payload to the Core v2
// /api/v2/events/ingest body. Legacy fields that do not exist in v2 are
// reported as unmapped so a client does not silently lose data.
func TranslateEventBody(v1Body []byte) ([]byte, []string, error) {
	var in map[string]json.RawMessage
	if err := json.Unmarshal(v1Body, &in); err != nil {
		return nil, nil, fmt.Errorf("decode legacy event body: %w", err)
	}
	mapped := map[string]string{
		"event_id": "event_id", "agent_id": "agent_id", "session_id": "session_id",
		"event_type": "event_type", "actor": "actor", "content": "content",
		"occurred_at": "occurred_at", "source_uri": "source_uri", "source_record_id": "source_record_id",
		"scope": "scope", "metadata": "metadata",
	}
	out := map[string]json.RawMessage{}
	var unmapped []string
	for k, v := range in {
		dst, ok := mapped[k]
		if !ok {
			unmapped = append(unmapped, k)
			continue
		}
		out[dst] = v
	}
	if len(unmapped) > 0 {
		return nil, unmapped, fmt.Errorf("legacy event fields have no Core v2 equivalent: %s", strings.Join(unmapped, ", "))
	}
	b, err := json.Marshal(out)
	return b, nil, err
}
