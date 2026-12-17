package httpapi

import (
	"hippora/internal/core/domain"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCoreObservabilityRecordsMetricsAndRedactsPath(t *testing.T) {
	var buf strings.Builder
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	srv := NewCore(&coreAPIFake{}, testAuthorizer{principal: Principal{Subject: "test", ReadableScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}}}, logger)

	// /health with query string: route label must be "health" and query must not be logged.
	req := httptest.NewRequest(http.MethodGet, "/health?token=SECRET&mem=content", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}

	// unknown path with a memory-like id
	req2 := httptest.NewRequest(http.MethodGet, "/api/v2/memories/secret-memory-id?x=1", nil)
	srv.ServeHTTP(httptest.NewRecorder(), req2)

	m := srv.MetricsSnapshot()
	if m.Total != 2 || m.ByRoute["health"] != 1 || m.ByRoute["memory_by_id"] != 1 {
		t.Fatalf("metrics = %+v", m)
	}
	if m.Status2xx < 1 {
		t.Fatalf("2xx = %d", m.Status2xx)
	}
	logged := buf.String()
	if strings.Contains(logged, "SECRET") || strings.Contains(logged, "secret-memory-id") || strings.Contains(logged, "content") {
		t.Fatalf("observability log leaked sensitive data: %s", logged)
	}
}
