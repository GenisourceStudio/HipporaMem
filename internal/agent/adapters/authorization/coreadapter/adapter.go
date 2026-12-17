// Package coreadapter bridges Core HTTP/MCP principal scopes to the reusable
// default-deny Guard (AGT-007 runtime wiring). It maps without changing the
// existing entry-point behaviour: the Guard is an additional, optional check.
package coreadapter

import (
	"context"

	authz "hippora/internal/agent/adapters/authorization"
	coredomain "hippora/internal/core/domain"
	legacydomain "hippora/internal/domain"
	"hippora/internal/httpapi"
)

// Guard is the narrow authorization surface consumable by transports.
type Guard interface {
	Check(context.Context, authz.EntryPoint, authz.Operation, authz.Scope, authz.Scope) error
}

// PrincipalToCaller maps an HTTP/MCP principal to a Guard caller scope. The
// agent ID is the credential subject; the type is inferred from the granted
// scopes (personal by default, project when any project grant is present).
func PrincipalToCaller(p httpapi.Principal) authz.Scope {
	caller := authz.Scope{AgentID: p.Subject}
	caller.Type = legacydomain.ScopeType(coredomain.ScopePersonal)
	projectID := ""
	for _, s := range append(append([]coredomain.Scope(nil), p.ReadableScopes...), p.WritableScopes...) {
		if s.Type == coredomain.ScopeProject && s.ID != "" {
			caller.Type = legacydomain.ScopeType(coredomain.ScopeProject)
			projectID = s.ID
			break
		}
	}
	caller.ProjectID = projectID
	return caller
}

// CoreScopeToTarget maps a canonical Core scope to a Guard target scope.
// agentID is the owner/subject recorded for the target; for project scopes
// Core does not pin an owner, so the caller subject is used to satisfy the
// Guard's target-identity requirement without changing project ID matching.
func CoreScopeToTarget(s coredomain.Scope, agentID string) authz.Scope {
	target := authz.Scope{Type: legacydomain.ScopeType(s.Type), AgentID: agentID}
	switch s.Type {
	case coredomain.ScopeProject:
		target.ProjectID = s.ID
	case coredomain.ScopeAgentPrivate:
		target.AgentID = s.ID
	}
	return target
}

// Authorize checks one Core scope operation through the Guard.
func Authorize(ctx context.Context, guard Guard, entry authz.EntryPoint, op authz.Operation, p httpapi.Principal, target coredomain.Scope) error {
	if guard == nil {
		return nil
	} // optional: existing entry-point checks remain authoritative
	return guard.Check(ctx, entry, op, PrincipalToCaller(p), CoreScopeToTarget(target, p.Subject))
}

// HTTPGuard returns a httpapi.CoreGuardFunc wired to the shared Guard. The
// composition root passes it to CoreServer.WithAuthorizationGuard (AGT-007).
// It is optional/additive: nil keeps the existing principal checks only.
func HTTPGuard(g Guard) func(ctx context.Context, entry string, op string, p httpapi.Principal, target coredomain.Scope) error {
	return func(ctx context.Context, entry, op string, p httpapi.Principal, target coredomain.Scope) error {
		return g.Check(ctx, authz.EntryPoint(entry), authz.Operation(op), PrincipalToCaller(p), CoreScopeToTarget(target, p.Subject))
	}
}
