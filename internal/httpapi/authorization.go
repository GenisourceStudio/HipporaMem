package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"hippora/internal/core/domain"
)

var (
	ErrUnauthenticated = errors.New("HTTP caller is not authenticated")
	ErrForbidden       = errors.New("HTTP caller is not authorized for the requested scope")
)

// Principal is the transport-resolved identity and its explicit scope grants.
// A transport must never construct it directly from caller-controlled scope
// fields in a request body or query string.
type Principal struct {
	Subject        string
	ReadableScopes []domain.Scope
	WritableScopes []domain.Scope
}

// Authorizer authenticates an HTTP request and resolves its scope grants.
// Implementations may use a local IPC identity, a token, or another explicit
// trust mechanism. There is deliberately no permissive default implementation.
type Authorizer interface {
	Authorize(context.Context, *http.Request) (Principal, error)
}

// ResolvePrincipal applies structural validation to an Authorizer result.
// Empty scope grants fail closed; they never mean unrestricted access.
func ResolvePrincipal(ctx context.Context, request *http.Request, authorizer Authorizer) (Principal, error) {
	if authorizer == nil {
		return Principal{}, ErrUnauthenticated
	}
	principal, err := authorizer.Authorize(ctx, request)
	if err != nil {
		if errors.Is(err, ErrUnauthenticated) || errors.Is(err, ErrForbidden) {
			return Principal{}, err
		}
		return Principal{}, fmt.Errorf("authorize HTTP caller: %w", err)
	}
	if err := principal.Validate(); err != nil {
		return Principal{}, fmt.Errorf("invalid authorized principal: %w", err)
	}
	return principal, nil
}

// Validate rejects incomplete identities, invalid/duplicate grants, and write
// grants that are not also readable. Authorization is exact scope equality.
func (p Principal) Validate() error {
	if p.Subject == "" {
		return errors.New("principal subject is required")
	}
	if len(p.ReadableScopes) == 0 {
		return errors.New("principal must have at least one readable scope")
	}
	readable, err := validateScopes(p.ReadableScopes, "readable")
	if err != nil {
		return err
	}
	writable, err := validateScopes(p.WritableScopes, "writable")
	if err != nil {
		return err
	}
	for key := range writable {
		if _, ok := readable[key]; !ok {
			return fmt.Errorf("writable scope %q is not readable", key)
		}
	}
	return nil
}

func validateScopes(scopes []domain.Scope, label string) (map[string]struct{}, error) {
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return nil, fmt.Errorf("invalid %s scope: %w", label, err)
		}
		key := scopeKey(scope)
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("duplicate %s scope %q", label, key)
		}
		seen[key] = struct{}{}
	}
	return seen, nil
}

func scopeKey(scope domain.Scope) string {
	return string(scope.Type) + "\x00" + scope.ID
}

func (p Principal) CanRead(scope domain.Scope) bool {
	return containsScope(p.ReadableScopes, scope)
}

func (p Principal) CanWrite(scope domain.Scope) bool {
	return containsScope(p.WritableScopes, scope)
}

func containsScope(scopes []domain.Scope, target domain.Scope) bool {
	for _, scope := range scopes {
		if scope == target {
			return true
		}
	}
	return false
}
