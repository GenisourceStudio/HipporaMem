package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"hippora/internal/core/domain"
)

type testAuthorizer struct {
	principal Principal
	err       error
}

func (a testAuthorizer) Authorize(context.Context, *http.Request) (Principal, error) {
	return a.principal, a.err
}

func TestResolvePrincipalRequiresExplicitAuthorizer(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/memories", nil)
	if _, err := ResolvePrincipal(context.Background(), request, nil); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("ResolvePrincipal error = %v, want ErrUnauthenticated", err)
	}
}

func TestResolvePrincipalRejectsEmptyAndInvalidGrants(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/memories", nil)
	tests := []struct {
		name      string
		principal Principal
	}{
		{name: "empty readable scopes", principal: Principal{Subject: "agent-a"}},
		{name: "invalid scope", principal: Principal{Subject: "agent-a", ReadableScopes: []domain.Scope{{Type: "unknown"}}}},
		{name: "write scope not readable", principal: Principal{Subject: "agent-a", ReadableScopes: []domain.Scope{{Type: domain.ScopePersonal}}, WritableScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "project-a"}}}},
		{name: "duplicate scope", principal: Principal{Subject: "agent-a", ReadableScopes: []domain.Scope{{Type: domain.ScopePersonal}, {Type: domain.ScopePersonal}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ResolvePrincipal(context.Background(), request, testAuthorizer{principal: test.principal})
			if err == nil {
				t.Fatal("ResolvePrincipal unexpectedly accepted invalid grants")
			}
		})
	}
}

func TestPrincipalScopeChecksAreExact(t *testing.T) {
	projectA := domain.Scope{Type: domain.ScopeProject, ID: "project-a"}
	projectB := domain.Scope{Type: domain.ScopeProject, ID: "project-b"}
	principal := Principal{
		Subject: "agent-a",
		ReadableScopes: []domain.Scope{{Type: domain.ScopePersonal}, projectA},
		WritableScopes: []domain.Scope{projectA},
	}
	if err := principal.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !principal.CanRead(projectA) || principal.CanRead(projectB) {
		t.Fatal("read grants must match the exact scope")
	}
	if principal.CanWrite(domain.Scope{Type: domain.ScopePersonal}) || !principal.CanWrite(projectA) {
		t.Fatal("write grants must match the exact writable scope")
	}
}

func TestResolvePrincipalPreservesAuthenticationErrors(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/memories", nil)
	_, err := ResolvePrincipal(context.Background(), request, testAuthorizer{err: ErrForbidden})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("ResolvePrincipal error = %v, want ErrForbidden", err)
	}
}
