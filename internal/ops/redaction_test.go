package ops

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

func TestScanFieldsDetectsForbiddenFieldsAndValues(t *testing.T) {
	tests := []struct {
		name  string
		field map[string]any
		kind  SensitiveKind
	}{
		{"query text", map[string]any{"query": "where is my notebook"}, KindQueryText},
		{"body", map[string]any{"body": "raw request body"}, KindQueryText},
		{"authorization header", map[string]any{"Authorization": "Bearer abcdefghijklmnop"}, KindToken},
		{"api key field", map[string]any{"api-key": "secret-value"}, KindToken},
		{"token value", map[string]any{"message": "use token sk-abcdefgh12345678"}, KindToken},
		{"local path", map[string]any{"file": "/Users/dingdongdong/Workspace/private.db"}, KindPath},
		{"windows path", map[string]any{"file": `C:\Users\alice\secret.txt`}, KindPath},
		{"url query", map[string]any{"url": "https://example.com/search?q=private"}, KindURLQuery},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings := ScanFields(tc.field)
			if len(findings) == 0 {
				t.Fatal("expected a sensitive-data finding")
			}
			found := false
			for _, finding := range findings {
				if finding.Kind == tc.kind {
					found = true
				}
			}
			if !found {
				t.Fatalf("findings = %+v, want kind %q", findings, tc.kind)
			}
		})
	}
}

func TestScanFieldsAllowsFixedRouteLabels(t *testing.T) {
	fields := SafeHTTPFields("POST", "recall", 200, 12)
	if findings := ScanFields(fields); len(findings) != 0 {
		t.Fatalf("safe fields flagged: %+v", findings)
	}
}

func TestRedactText(t *testing.T) {
	tests := []struct {
		in       string
		wantGone string
		wantKeep string
	}{
		{"caller used Bearer abcdefghijklmnop for auth", "abcdefghijklmnop", "caller used"},
		{"db at /Users/dingdongdong/Workspace/AI-Agent/HipporaMem/data", "/Users/dingdongdong", "db at"},
		{"fetch https://example.com/recall?query=private now", "query=private", "fetch"},
		{"token: sk-abcdefgh12345678", "sk-abcdefgh12345678", "[REDACTED_TOKEN]"},
	}
	for _, tc := range tests {
		got := RedactText(tc.in)
		if strings.Contains(got, tc.wantGone) {
			t.Errorf("RedactText(%q) = %q, still contains %q", tc.in, got, tc.wantGone)
		}
		if !strings.Contains(got, tc.wantKeep) {
			t.Errorf("RedactText(%q) = %q, lost safe text %q", tc.in, got, tc.wantKeep)
		}
	}
}

func sampleTrace() application.RetrievalTrace {
	return application.RetrievalTrace{
		RequestID:       "req-123",
		QueryHash:       application.HashQuery("private query text"),
		Scopes:          []domain.Scope{{Type: domain.ScopeProject, ID: "ops-project"}},
		RouteNames:      []string{"fts"},
		RouteCandidates: map[string]int{"fts": 12},
		Filtered:        3,
		FusedCount:      9,
		SelectedIDs:     []string{"memory-secret-id"},
		TokenBudget:     2048,
		EstimatedTokens: 512,
		LatencyMS:       15,
		CreatedAt:       time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestSafeRetrievalTraceIsContentFree(t *testing.T) {
	trace := sampleTrace()
	safe := SafeRetrievalTrace(trace)
	encoded := MustSafeJSON(safe)
	for _, leaked := range []string{"private query text", "memory-secret-id", "ops-project", "req-123"} {
		if strings.Contains(encoded, leaked) {
			t.Errorf("safe trace leaked %q: %s", leaked, encoded)
		}
	}
	if safe["query_hash"] != trace.QueryHash {
		t.Errorf("query_hash = %v, want %v", safe["query_hash"], trace.QueryHash)
	}
	if safe["selected_count"] != 1 || safe["route_candidates"] != 12 || safe["filtered"] != 3 {
		t.Errorf("counters missing from safe trace: %v", safe)
	}
	if _, ok := safe["query"]; ok {
		t.Error("safe trace contains a query field")
	}
}

func TestAuditRetrievalTrace(t *testing.T) {
	clean := sampleTrace()
	if findings := AuditRetrievalTrace(clean); len(findings) != 0 {
		t.Fatalf("content-free trace flagged: %+v", findings)
	}

	tainted := sampleTrace()
	tainted.RequestID = "Bearer abcdefghijklmnop"
	tainted.Scopes = []domain.Scope{{Type: domain.ScopeProject, ID: "/Users/dingdongdong/private"}}
	findings := AuditRetrievalTrace(tainted)
	var kinds []SensitiveKind
	for _, finding := range findings {
		kinds = append(kinds, finding.Kind)
	}
	if !containsKind(kinds, KindToken) || !containsKind(kinds, KindPath) {
		t.Fatalf("tainted trace findings = %+v, want token and path", findings)
	}
}

func TestAuditHTTPFieldsBinding(t *testing.T) {
	if findings := AuditHTTPFields(SafeHTTPFields("GET", "health", 200, 0)); len(findings) != 0 {
		t.Fatalf("safe HTTP fields flagged: %+v", findings)
	}
	raw := map[string]any{
		"method": "GET",
		"route":  "/api/v2/memories/mem-123?query=secret",
		"status": 200,
	}
	findings := AuditHTTPFields(raw)
	if !containsFinding(findings, KindRawRoute) {
		t.Fatalf("raw path not flagged: %+v", findings)
	}
	if findings := AuditHTTPFields(map[string]any{"query": "private", "route": "recall"}); !containsFinding(findings, KindQueryText) {
		t.Fatalf("query field not flagged: %+v", findings)
	}

	// Bind to the real Core HTTP observability struct: its JSON field names
	// must pass the same policy scan.
	metrics := httpapi.CoreRequestMetrics{Total: 3, ByRoute: map[string]int64{"recall": 3}, Status2xx: 3}
	encoded, err := json.Marshal(metrics)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if findings := ScanFields(fields); len(findings) != 0 {
		t.Fatalf("CoreRequestMetrics fields violate policy: %+v", findings)
	}
}

func TestSanitizeForProviderRemovesSensitiveBoundaryData(t *testing.T) {
	payload := map[string]any{
		"query":         "private user question",
		"authorization": "Bearer abcdefghijklmnop",
		"model":         "gemma-local",
		"messages": []any{
			map[string]any{"role": "user", "content": "read /Users/dingdongdong/private.txt"},
			map[string]any{"role": "system", "text": "token: sk-abcdefgh12345678"},
		},
		"labels": map[string]string{"source": "keep-me", "secret": "drop-me"},
	}
	sanitized, ok := SanitizeForProvider(payload).(map[string]any)
	if !ok {
		t.Fatal("sanitized payload is not a map")
	}
	if _, exists := sanitized["query"]; exists {
		t.Error("query survived provider sanitization")
	}
	if _, exists := sanitized["authorization"]; exists {
		t.Error("authorization survived provider sanitization")
	}
	if sanitized["model"] != "gemma-local" {
		t.Errorf("safe field changed: %v", sanitized["model"])
	}
	encoded := MustSafeJSON(sanitized)
	for _, leaked := range []string{"private user question", "abcdefghijklmnop", "/Users/dingdongdong", "sk-abcdefgh12345678", "drop-me"} {
		if strings.Contains(encoded, leaked) {
			t.Errorf("provider payload leaked %q: %s", leaked, encoded)
		}
	}
	messages, ok := sanitized["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("sanitized messages = %v", sanitized["messages"])
	}
	first, ok := messages[0].(map[string]any)
	if !ok || first["role"] != "user" {
		t.Fatalf("sanitized first message = %v", messages[0])
	}
	if _, exists := first["content"]; exists {
		t.Error("forbidden content field survived inside nested message")
	}
}

func containsKind(kinds []SensitiveKind, want SensitiveKind) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}
	return false
}

func containsFinding(findings []SensitiveFinding, want SensitiveKind) bool {
	for _, finding := range findings {
		if finding.Kind == want {
			return true
		}
	}
	return false
}
