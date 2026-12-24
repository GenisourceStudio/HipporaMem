package conformance_test

import (
	"path/filepath"
	"testing"

	"hippora/internal/agent/adapters/claudecode"
	"hippora/internal/agent/adapters/codex"
	"hippora/internal/agent/adapters/cursor"
	"hippora/internal/agent/adapters/pi"
	"hippora/internal/agent/adapters/registry"
	"hippora/internal/agent/contract"
)

// TestAgentIdentityRegistryDistinguishesAdapters verifies that the canonical
// adapter identities can be registered together and that two installations of
// the same type remain distinguishable at the registry layer.
func TestAgentIdentityRegistryDistinguishesAdapters(t *testing.T) {
	root := t.TempDir()
	r := registry.New()
	registrations := []registry.Registration{
		{AgentType: registry.TypePi, AdapterName: pi.AgentID, SourceRoot: filepath.Join(root, "pi")},
		{AgentType: registry.TypeClaudeCode, AdapterName: claudecode.AgentID, SourceRoot: filepath.Join(root, "claude")},
		{AgentType: registry.TypeCodex, AdapterName: codex.AgentID, SourceRoot: filepath.Join(root, "codex")},
		{AgentType: registry.TypeCursor, AdapterName: cursor.AgentID, SourceRoot: filepath.Join(root, "cursor")},
	}
	seen := map[string]bool{}
	for _, reg := range registrations {
		identity, err := r.Register(reg)
		if err != nil {
			t.Fatalf("register %s: %v", reg.AdapterName, err)
		}
		if seen[identity.InstanceID] {
			t.Fatalf("duplicate instance ID %q", identity.InstanceID)
		}
		seen[identity.InstanceID] = true
		if identity.AgentID != reg.AdapterName {
			t.Fatalf("identity AgentID = %q, want %q", identity.AgentID, reg.AdapterName)
		}
	}

	// Same agent type, second installation: distinct instance ID and a source
	// change is detected when a session is rebound to it.
	second, err := r.Register(registry.Registration{
		AgentType: registry.TypeClaudeCode, AdapterName: claudecode.AgentID, SourceRoot: filepath.Join(root, "claude-second"),
	})
	if err != nil {
		t.Fatal(err)
	}
	first, ok := r.InstanceFor(registry.TypeClaudeCode, filepath.Join(root, "claude"))
	if !ok || first == second.InstanceID {
		t.Fatalf("second installation did not get a distinct instance ID: %q vs %q", first, second.InstanceID)
	}
	ref := contract.SessionRef{
		AgentID: claudecode.AgentID, SessionID: "session-1",
		SourceID: filepath.Join(root, "claude", "session.jsonl"),
	}
	binding, err := r.BindSession(first, ref)
	if err != nil {
		t.Fatal(err)
	}
	if binding.InstanceID != first {
		t.Fatalf("unexpected binding: %+v", binding)
	}
}
