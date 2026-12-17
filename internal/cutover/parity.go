// Package cutover records the HTTP/MCP runtime cutover inventory (RUN-001/002)
// and the acceptance gaps that must be closed before legacy retirement
// (RUN-003). It is static, code-reviewed evidence: it does not switch any
// runtime by itself.
package cutover

// Route is one legacy capability and its Core-backed counterpart.
type Route struct {
	Legacy string `json:"legacy"`
	Core   string `json:"core"`
	Status string `json:"status"` // covered | partial | gap
	Note   string `json:"note"`
}

// HTTPRoutes is the HTTP v1 -> v2 cutover inventory.
var HTTPRoutes = []Route{
	{"GET /health", "GET /health", "covered", "Both servers expose a health endpoint."},
	{"POST /api/v1/memories", "POST /api/v2/memories", "covered", "Core CreateMemory via application.API."},
	{"GET /api/v1/memories/{id}", "GET /api/v2/memories/{id}", "covered", "Core GetMemory + scope check."},
	{"POST /api/v1/memories/search", "POST /api/v2/recall", "covered", "Core Recall returns items + Context bundle."},
	{"POST /api/v1/context/build", "POST /api/v2/recall (Context field)", "covered", "ContextBundle is part of RetrievalResult."},
	{"POST /api/v1/events", "-", "gap", "Legacy event ingestion runs the old LLM formation pipeline; Core API has no IngestEvent. A Core ingest/seam is required before RUN-001 can be accepted."},
}

// MCPTool is one legacy MCP tool and its Core counterpart.
type MCPTool struct {
	Legacy string `json:"legacy"`
	Core   string `json:"core"`
	Status string `json:"status"`
	Note   string `json:"note"`
}

// MCPTools is the MCP v1 -> v2 cutover inventory.
var MCPTools = []MCPTool{
	{"hippora_create_memory", "hippora_core_create_memory", "covered", "Core scope-authorized create."},
	{"hippora_get_memory", "hippora_core_get_memory", "covered", "Core scope-authorized read."},
	{"hippora_delete_memory", "hippora_core_delete_memory", "covered", "Core scope-authorized delete."},
	{"hippora_search_memories", "hippora_core_recall", "covered", "Core Recall supersedes legacy search."},
	{"hippora_build_context", "hippora_core_recall (Context)", "covered", "ContextBundle returned by Core Recall."},
	{"hippora_ingest_event", "-", "gap", "No Core equivalent; same blocker as HTTP /api/v1/events."},
	{"-", "hippora_core_update_memory", "covered", "New Core capability."},
	{"-", "hippora_core_archive_memory", "covered", "New Core capability."},
	{"-", "hippora_core_restore_memory", "covered", "New Core capability."},
}

// Gaps returns all uncovered legacy capabilities (RUN-001/002 blockers).
func Gaps() []string {
	var out []string
	for _, r := range HTTPRoutes {
		if r.Status != "covered" {
			out = append(out, "HTTP "+r.Legacy+": "+r.Note)
		}
	}
	for _, t := range MCPTools {
		if t.Status != "covered" && t.Legacy != "-" {
			out = append(out, "MCP "+t.Legacy+": "+t.Note)
		}
	}
	return out
}
