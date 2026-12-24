// Package registry provides a stable Agent identity registry for read-only
// session adapters.
//
// The AgentID identifies the agent *type* (pi, claude_code, codex, cursor).
// Two installations of the same agent type must remain distinguishable, so a
// Registry also derives an InstanceID from the canonical absolute source root.
// A SessionBinding then ties one contract.SessionRef to exactly one instance
// and source path. All derivations are deterministic and process-restart safe;
// no wall-clock or random values are used.
package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"hippora/internal/agent/contract"
)

// AgentType is the canonical adapter type used as the stable AgentID.
type AgentType string

// Canonical agent types supported by the adapter layer.
const (
	TypePi         AgentType = "pi"
	TypeClaudeCode AgentType = "claude_code"
	TypeCodex      AgentType = "codex"
	TypeCursor     AgentType = "cursor"
)

// Identity identifies one physical agent instance reading from one source root.
type Identity struct {
	AgentID    string    `json:"agent_id"`
	InstanceID string    `json:"instance_id"`
	AgentType  AgentType `json:"agent_type"`
	SourceRoot string    `json:"source_root"`
}

// Registration declares the adapter name and source root for an agent type.
type Registration struct {
	AgentType   AgentType
	AdapterName string
	SourceRoot  string
}

// SessionBinding binds one discovered session to a registered instance.
type SessionBinding struct {
	InstanceID string `json:"instance_id"`
	AgentID    string `json:"agent_id"`
	SessionID  string `json:"session_id"`
	SourceID   string `json:"source_id"`
}

// Registry is a concurrency-safe collection of agent identities and bindings.
type Registry struct {
	mu sync.RWMutex

	identityByInstance map[string]Identity
	agentTypeByName    map[string]AgentType
	instanceByRoot     map[string]string
	bindingBySession   map[string]SessionBinding
}

// New creates an empty Registry.
func New() *Registry {
	return &Registry{
		identityByInstance: make(map[string]Identity),
		agentTypeByName:    make(map[string]AgentType),
		instanceByRoot:     make(map[string]string),
		bindingBySession:   make(map[string]SessionBinding),
	}
}

// CanonicalRoot returns an absolute, cleaned, symlink-resolved root when the
// path exists. It is the stable input to InstanceID derivation.
func CanonicalRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) {
		return "", fmt.Errorf("agent source root %q must be an absolute path", root)
	}
	clean := filepath.Clean(root)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved), nil
	}
	return clean, nil
}

// InstanceIDFor deterministically derives an instance ID from an agent type
// and canonical source root. The same pair always yields the same ID; two
// different roots (or types) never collide.
func InstanceIDFor(agentType AgentType, sourceRoot string) (string, error) {
	if strings.TrimSpace(string(agentType)) == "" || strings.ContainsRune(string(agentType), 0) {
		return "", errors.New("agent type is required")
	}
	root, err := CanonicalRoot(sourceRoot)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(string(agentType) + "\x00" + root))
	return string(agentType) + ":" + hex.EncodeToString(sum[:8]), nil
}

// Register records an adapter instance. Registering the same type/root pair
// twice is idempotent; conflicting adapter names or roots are rejected.
func (r *Registry) Register(reg Registration) (Identity, error) {
	agentType := AgentType(strings.TrimSpace(string(reg.AgentType)))
	adapterName := strings.TrimSpace(reg.AdapterName)
	if agentType == "" || adapterName == "" {
		return Identity{}, errors.New("agent type and adapter name are required")
	}
	if adapterName != string(agentType) {
		return Identity{}, fmt.Errorf("adapter name %q does not match agent type %q", adapterName, agentType)
	}
	root, err := CanonicalRoot(reg.SourceRoot)
	if err != nil {
		return Identity{}, err
	}
	instanceID, err := InstanceIDFor(agentType, root)
	if err != nil {
		return Identity{}, err
	}
	identity := Identity{
		AgentID: string(agentType), InstanceID: instanceID,
		AgentType: agentType, SourceRoot: root,
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.agentTypeByName[adapterName]; ok && existing != agentType {
		return Identity{}, fmt.Errorf("adapter name %q already registered for %q", adapterName, existing)
	}
	rootKey := string(agentType) + "\x00" + root
	if existingID, ok := r.instanceByRoot[rootKey]; ok {
		if existingID != instanceID {
			return Identity{}, fmt.Errorf("source root %q already registered as %q", root, existingID)
		}
		return r.identityByInstance[existingID], nil
	}
	if existing, ok := r.identityByInstance[instanceID]; ok {
		if existing.SourceRoot != root || existing.AgentType != agentType {
			return Identity{}, fmt.Errorf("instance ID %q already registered for a different source", instanceID)
		}
		return existing, nil
	}
	r.identityByInstance[instanceID] = identity
	r.agentTypeByName[adapterName] = agentType
	r.instanceByRoot[rootKey] = instanceID
	return identity, nil
}

// Resolve returns a registered identity by InstanceID.
func (r *Registry) Resolve(instanceID string) (Identity, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	identity, ok := r.identityByInstance[instanceID]
	return identity, ok
}

// InstanceFor returns the InstanceID registered for an agent type and root.
func (r *Registry) InstanceFor(agentType AgentType, sourceRoot string) (string, bool) {
	root, err := CanonicalRoot(sourceRoot)
	if err != nil {
		return "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	instanceID, ok := r.instanceByRoot[string(agentType)+"\x00"+root]
	return instanceID, ok
}

// Identities returns all registered identities sorted by InstanceID.
func (r *Registry) Identities() []Identity {
	r.mu.RLock()
	defer r.mu.RUnlock()
	identities := make([]Identity, 0, len(r.identityByInstance))
	for _, identity := range r.identityByInstance {
		identities = append(identities, identity)
	}
	sort.Slice(identities, func(i, j int) bool { return identities[i].InstanceID < identities[j].InstanceID })
	return identities
}

// BindSession attaches a discovered session reference to a registered instance.
// Rebinding the same AgentID/SessionID to a different source or instance is a
// source identity change and fails with contract.ErrSourceChanged.
func (r *Registry) BindSession(instanceID string, ref contract.SessionRef) (SessionBinding, error) {
	identity, ok := r.Resolve(instanceID)
	if !ok {
		return SessionBinding{}, fmt.Errorf("unregistered agent instance %q", instanceID)
	}
	if ref.AgentID != identity.AgentID || ref.SessionID == "" || ref.SourceID == "" {
		return SessionBinding{}, errors.New("session ref does not match the registered agent identity")
	}
	binding := SessionBinding{
		InstanceID: instanceID, AgentID: ref.AgentID,
		SessionID: ref.SessionID, SourceID: ref.SourceID,
	}
	key := ref.AgentID + "\x00" + ref.SessionID

	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.bindingBySession[key]; ok {
		if existing.InstanceID != instanceID {
			return SessionBinding{}, fmt.Errorf("%w: session %s/%s moved to instance %s", contract.ErrSourceChanged, ref.AgentID, ref.SessionID, instanceID)
		}
		if existing.SourceID != ref.SourceID {
			return SessionBinding{}, fmt.Errorf("%w: session %s/%s source changed from %q to %q", contract.ErrSourceChanged, ref.AgentID, ref.SessionID, existing.SourceID, ref.SourceID)
		}
		return existing, nil
	}
	r.bindingBySession[key] = binding
	return binding, nil
}

// SessionBinding returns a previously recorded binding.
func (r *Registry) SessionBinding(agentID, sessionID string) (SessionBinding, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	binding, ok := r.bindingBySession[agentID+"\x00"+sessionID]
	return binding, ok
}
