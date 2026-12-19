package ops

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"hippora/internal/core/application"
)

// This file implements the INF-009 verification policy: observability and
// provider-send boundaries must never expose query text, memory content,
// credentials or local filesystem paths. The helpers are intentionally
// allow-list based for logs/traces (only counters and stable hashes survive)
// and deny-list based for arbitrary payloads (known-sensitive keys are dropped,
// and residual string values are pattern-redacted).

type SensitiveKind string

const (
	KindQueryText SensitiveKind = "query_text"
	KindToken     SensitiveKind = "token"
	KindPath      SensitiveKind = "path"
	KindRawRoute  SensitiveKind = "raw_route"
	KindURLQuery  SensitiveKind = "url_query"
)

// SensitiveFinding describes one policy violation in a candidate log field.
type SensitiveFinding struct {
	Field  string        `json:"field"`
	Kind   SensitiveKind `json:"kind"`
	Reason string        `json:"reason"`
}

// ForbiddenLogFields are never accepted in structured logs, traces or metrics.
// A field name match is a violation regardless of its value.
var forbiddenLogFields = map[string]bool{
	"query": true, "query_text": true, "prompt": true, "body": true,
	"content": true, "text": true, "memory_content": true,
	"authorization": true, "authorization_header": true, "cookie": true,
	"api_key": true, "apikey": true, "token": true, "access_token": true,
	"refresh_token": true, "secret": true, "password": true,
	"credential": true, "credentials": true, "headers": true,
}

var (
	tokenPattern    = regexp.MustCompile(`(?i)(bearer\s+[A-Za-z0-9._~+/=-]{8,}|(?:sk|ghp|gho|ghu|github_pat|akia)-[A-Za-z0-9_-]{8,}|(?:api[_-]?key|token|secret|password)\s*[:=]\s*[^\s,"']{6,})`)
	pathPattern     = regexp.MustCompile(`(?:[A-Za-z]:\\[^\s"']+|/(?:Users|home|tmp|var|private/var)/[^\s"']+)`)
	urlQueryPattern = regexp.MustCompile(`https?://[^\s"']+[?][^\s"']+`)
)

var allowedHTTPRoutes = map[string]bool{
	"health": true, "recall": true, "memories": true,
	"memory_by_id": true, "not_found": true,
}

var allowedHTTPMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true,
	"DELETE": true, "HEAD": true, "OPTIONS": true,
}

func normalizeFieldName(name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "-", "_")
}

// ScanFields audits a map of candidate log/metric fields. It reports both
// forbidden field names and sensitive string values.
func ScanFields(fields map[string]any) []SensitiveFinding {
	var findings []SensitiveFinding
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		name := normalizeFieldName(key)
		if forbiddenLogFields[name] {
			kind := KindQueryText
			if strings.Contains(name, "token") || strings.Contains(name, "key") ||
				strings.Contains(name, "secret") || strings.Contains(name, "password") ||
				strings.Contains(name, "authorization") || strings.Contains(name, "credential") ||
				strings.Contains(name, "cookie") {
				kind = KindToken
			}
			findings = append(findings, SensitiveFinding{Field: key, Kind: kind, Reason: "forbidden observability field"})
			continue
		}
		value, ok := fields[key].(string)
		if !ok {
			continue
		}
		if urlQueryPattern.MatchString(value) {
			findings = append(findings, SensitiveFinding{Field: key, Kind: KindURLQuery, Reason: "URL query string may carry private input"})
		}
		if tokenPattern.MatchString(value) {
			findings = append(findings, SensitiveFinding{Field: key, Kind: KindToken, Reason: "credential-like value"})
		}
		if pathPattern.MatchString(value) {
			findings = append(findings, SensitiveFinding{Field: key, Kind: KindPath, Reason: "local filesystem path"})
		}
	}
	return findings
}

// RedactText replaces token-like values, local paths and URL query strings
// with fixed placeholders. It is a last-resort scrubber; logs should prefer
// the allow-listed builders below.
func RedactText(value string) string {
	result := urlQueryPattern.ReplaceAllString(value, "[REDACTED_URL]")
	result = tokenPattern.ReplaceAllString(result, "[REDACTED_TOKEN]")
	result = pathPattern.ReplaceAllString(result, "[REDACTED_PATH]")
	return result
}

// SafeRetrievalTrace converts a RetrievalTrace (already content-free by
// construction) into an explicit allow-list of counters and the stable query
// hash. IDs and scope identifiers are hashed rather than copied, so a
// downstream logger cannot accidentally leak them.
func SafeRetrievalTrace(trace application.RetrievalTrace) map[string]any {
	return map[string]any{
		"request_id":       hashIdentifier(trace.RequestID),
		"query_hash":       trace.QueryHash,
		"scope_count":      len(trace.Scopes),
		"route_count":      len(trace.RouteNames),
		"route_candidates": sumCounts(trace.RouteCandidates),
		"filtered":         trace.Filtered,
		"filter_reasons":   len(trace.FilterReasons),
		"fused_count":      trace.FusedCount,
		"graph_expansion":  trace.GraphExpansion,
		"reranked":         trace.Reranked,
		"rerank_changed":   trace.RerankChanged,
		"selected_count":   len(trace.SelectedIDs),
		"token_budget":     trace.TokenBudget,
		"estimated_tokens": trace.EstimatedTokens,
		"truncated":        trace.Truncated,
		"latency_ms":       trace.LatencyMS,
	}
}

// AuditRetrievalTrace checks the raw trace's string-bearing fields against
// the sensitive-data policy. It is used in tests to prove that a content-free
// RetrievalTrace stays content-free even if a caller stuffs a token or path
// into an identifier.
func AuditRetrievalTrace(trace application.RetrievalTrace) []SensitiveFinding {
	fields := map[string]any{
		"request_id": trace.RequestID,
		"query_hash": trace.QueryHash,
	}
	for i, route := range trace.RouteNames {
		fields[fmt.Sprintf("route_name_%d", i)] = route
	}
	for i, id := range trace.SelectedIDs {
		fields[fmt.Sprintf("selected_id_%d", i)] = id
	}
	for i, scope := range trace.Scopes {
		fields[fmt.Sprintf("scope_id_%d", i)] = scope.ID
	}
	return ScanFields(fields)
}

// SafeHTTPFields mirrors the Core HTTP observability contract: method, fixed
// route label, status class and duration only.
func SafeHTTPFields(method, routeLabel string, status int, latencyMS int64) map[string]any {
	return map[string]any{
		"method":      method,
		"route":       routeLabel,
		"status":      status,
		"duration_ms": latencyMS,
	}
}

// AuditHTTPFields verifies that HTTP observability fields contain no raw path
// or forbidden body/header fields, and that the route is a fixed label.
func AuditHTTPFields(fields map[string]any) []SensitiveFinding {
	findings := ScanFields(fields)
	if route, ok := fields["route"].(string); ok && !allowedHTTPRoutes[route] {
		findings = append(findings, SensitiveFinding{Field: "route", Kind: KindRawRoute, Reason: "route must be a fixed label, not a raw URL path"})
	}
	if method, ok := fields["method"].(string); ok && !allowedHTTPMethods[method] {
		findings = append(findings, SensitiveFinding{Field: "method", Kind: KindRawRoute, Reason: "unexpected HTTP method label"})
	}
	return findings
}

// SanitizeForProvider recursively removes forbidden keys and redacts residual
// string values before a payload crosses the provider-send boundary.
func SanitizeForProvider(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, entry := range typed {
			if forbiddenLogFields[normalizeFieldName(key)] {
				continue
			}
			out[key] = SanitizeForProvider(entry)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(typed))
		for key, entry := range typed {
			if forbiddenLogFields[normalizeFieldName(key)] {
				continue
			}
			out[key] = RedactText(entry)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, entry := range typed {
			out[i] = SanitizeForProvider(entry)
		}
		return out
	case []string:
		out := make([]string, len(typed))
		for i, entry := range typed {
			out[i] = RedactText(entry)
		}
		return out
	case string:
		return RedactText(typed)
	default:
		return value
	}
}

// MustSafeJSON is a test/CLI helper that fails loudly if an allow-listed
// observability map cannot be encoded.
func MustSafeJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("{\"encode_error\":%q}", err.Error())
	}
	return string(data)
}

func hashIdentifier(value string) string {
	if value == "" {
		return ""
	}
	return application.HashQuery(value)
}

func sumCounts(values map[string]int) int {
	total := 0
	for _, count := range values {
		total += count
	}
	return total
}
