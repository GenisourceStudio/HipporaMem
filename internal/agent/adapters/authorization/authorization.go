// Package authorization provides one reusable, default-deny scope policy for
// all agent-facing entry points (HTTP API, MCP and retrieval).
//
// The policy mirrors the existing app.Scope visibility rules but is strict:
// missing or malformed fields deny instead of falling back to a broader scope.
// Callers must go through Guard.Check so that every entry point applies the
// same decision. This package does not read session raw content and does not
// depend on any transport.
package authorization

import (
	"context"
	"errors"
	"fmt"
)

// ErrDenied is the sentinel wrapped by every denial.
var ErrDenied = errors.New("scope authorization denied")

// DeniedError explains a denial without exposing resource content.
type DeniedError struct {
	Reason string
}

func (e *DeniedError) Error() string { return fmt.Sprintf("%s: %s", ErrDenied, e.Reason) }

func (e *DeniedError) Unwrap() error { return ErrDenied }

// IsDenied reports whether err is a scope authorization denial.
func IsDenied(err error) bool {
	var denied *DeniedError
	return errors.As(err, &denied)
}

func deny(reason string) error { return &DeniedError{Reason: reason} }

// Operation is the action attempted on a scoped resource.
type Operation string

const (
	OpRead   Operation = "read"
	OpWrite  Operation = "write"
	OpDelete Operation = "delete"
)

// ScopeType is the local authorization scope type (string-compatible with
// Core scopes; kept independent of the retired legacy domain package).
type ScopeType string

const (
	ScopePersonal     ScopeType = "personal"
	ScopeProject      ScopeType = "project"
	ScopeAgentPrivate ScopeType = "agent_private"
)

// Valid reports whether the scope type is one of the known values.
func (t ScopeType) Valid() bool {
	switch t {
	case ScopePersonal, ScopeProject, ScopeAgentPrivate:
		return true
	}
	return false
}

// EntryPoint identifies the logical caller path. Every entry point must use
// the same Guard so authorization cannot drift between transports.
type EntryPoint string

const (
	EntryAPI       EntryPoint = "api"
	EntryMCP       EntryPoint = "mcp"
	EntryRetrieval EntryPoint = "retrieval"
)

// Scope describes the active caller context or the visibility of a target.
type Scope struct {
	Type      ScopeType
	AgentID   string
	ProjectID string
}

// Authorizer applies the default-deny scope rules.
type Authorizer struct {
	// KnownAgents optionally restricts which AgentIDs may act. An empty set
	// accepts any non-empty AgentID.
	KnownAgents map[string]struct{}

	// LegacyInference permits an empty caller Type to be inferred from
	// ProjectID, matching the legacy app.Scope behavior. It is off by default
	// so a missing type is denied.
	LegacyInference bool
}

// New creates an Authorizer. Passing knownAgents restricts accepted AgentIDs.
func New(knownAgents ...string) *Authorizer {
	if len(knownAgents) == 0 {
		return &Authorizer{}
	}
	known := make(map[string]struct{}, len(knownAgents))
	for _, id := range knownAgents {
		if id != "" {
			known[id] = struct{}{}
		}
	}
	return &Authorizer{KnownAgents: known}
}

// Authorize returns nil only when the operation is permitted.
func (a *Authorizer) Authorize(_ context.Context, op Operation, caller, target Scope) error {
	if op != OpRead && op != OpWrite && op != OpDelete {
		return deny(fmt.Sprintf("unknown operation %q", op))
	}
	callerType, err := a.resolveCallerType(caller)
	if err != nil {
		return err
	}
	if caller.AgentID == "" {
		return deny("caller agent_id is required")
	}
	if len(a.KnownAgents) > 0 {
		if _, ok := a.KnownAgents[caller.AgentID]; !ok {
			return deny(fmt.Sprintf("caller agent %q is not registered", caller.AgentID))
		}
	}
	if !target.Type.Valid() {
		return deny("target scope type is missing or invalid")
	}
	if target.AgentID == "" {
		return deny("target agent_id is required")
	}
	if len(a.KnownAgents) > 0 {
		if _, ok := a.KnownAgents[target.AgentID]; !ok {
			return deny(fmt.Sprintf("target agent %q is not registered", target.AgentID))
		}
	}
	if err := validateScopeFields("caller", callerType, caller); err != nil {
		return err
	}
	if err := validateScopeFields("target", target.Type, target); err != nil {
		return err
	}

	switch target.Type {
	case ScopePersonal:
		// Personal/global memories are readable by any known agent, but only
		// the recording agent may modify or delete them.
		if op != OpRead && caller.AgentID != target.AgentID {
			return deny("personal scope write requires the recording agent")
		}
	case ScopeProject:
		if caller.ProjectID == "" || target.ProjectID == "" || caller.ProjectID != target.ProjectID {
			return deny("project scope requires an exact project_id match")
		}
		if caller.Type != "" && caller.Type != ScopeProject {
			return deny("caller scope type does not permit project access")
		}
	case ScopeAgentPrivate:
		if caller.AgentID != target.AgentID {
			return deny("agent_private scope requires an exact agent_id match")
		}
	default:
		return deny("unsupported target scope type")
	}
	return nil
}

func (a *Authorizer) resolveCallerType(caller Scope) (ScopeType, error) {
	if caller.Type != "" {
		if !caller.Type.Valid() {
			return "", deny(fmt.Sprintf("invalid caller scope type %q", caller.Type))
		}
		return caller.Type, nil
	}
	if a.LegacyInference {
		if caller.ProjectID != "" {
			return ScopeProject, nil
		}
		return ScopePersonal, nil
	}
	return "", deny("caller scope type is required")
}

func validateScopeFields(label string, scopeType ScopeType, scope Scope) error {
	switch scopeType {
	case ScopeProject:
		if scope.ProjectID == "" {
			return deny(label + " project scope requires project_id")
		}
	case ScopeAgentPrivate:
		if scope.AgentID == "" {
			return deny(label + " agent_private scope requires agent_id")
		}
		if scope.ProjectID != "" {
			return deny(label + " agent_private scope must not include project_id")
		}
	case ScopePersonal:
		if scope.ProjectID != "" {
			return deny(label + " personal scope must not include project_id")
		}
	default:
		return deny(label + " scope type is invalid")
	}
	return nil
}

// Guard is the single entry-point policy gate.
type Guard struct {
	authorizer *Authorizer
}

// NewGuard creates a Guard around an Authorizer.
func NewGuard(authorizer *Authorizer) *Guard {
	if authorizer == nil {
		authorizer = New()
	}
	return &Guard{authorizer: authorizer}
}

// Check authorizes an operation for one logical entry point. An unknown entry
// point is denied so a new transport cannot silently bypass the policy.
func (g *Guard) Check(ctx context.Context, entry EntryPoint, op Operation, caller, target Scope) error {
	switch entry {
	case EntryAPI, EntryMCP, EntryRetrieval:
	default:
		return deny(fmt.Sprintf("unknown entry point %q", entry))
	}
	return g.authorizer.Authorize(ctx, op, caller, target)
}
