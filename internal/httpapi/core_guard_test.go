package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hippora/internal/core/domain"
)

func TestCoreServerOptionalGuardDeniesAndAllows(t *testing.T) {
	api := &coreAPIFake{memory: domain.Memory{ID: "m1", Type: "fact", Content: "x", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Status: domain.MemoryActive}}
	authorizer := testAuthorizer{principal: Principal{Subject: "a", ReadableScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}, WritableScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "p"}}}}
	srv := NewCore(api, authorizer, nil)

	// without guard: allowed
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v2/memories/m1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("no guard status = %d", w.Code)
	}

	// guard that denies everything
	srv.WithAuthorizationGuard(func(context.Context, string, string, Principal, domain.Scope) error { return errors.New("deny") })
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v2/memories/m1", nil))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "FORBIDDEN") {
		t.Fatalf("denied status = %d body=%s", w.Code, w.Body.String())
	}

	// guard that allows
	srv.WithAuthorizationGuard(func(context.Context, string, string, Principal, domain.Scope) error { return nil })
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v2/memories/m1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("allowed status = %d", w.Code)
	}
}
