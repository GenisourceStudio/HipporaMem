package registry

import (
	"errors"
	"path/filepath"
	"testing"

	"hippora/internal/agent/contract"
)

func TestInstanceIDIsStableAndDistinguishesTypeAndRoot(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	idA1, err := InstanceIDFor(TypeClaudeCode, rootA)
	if err != nil {
		t.Fatal(err)
	}
	idA2, err := InstanceIDFor(TypeClaudeCode, rootA)
	if err != nil {
		t.Fatal(err)
	}
	idB, err := InstanceIDFor(TypeClaudeCode, rootB)
	if err != nil {
		t.Fatal(err)
	}
	idOtherType, err := InstanceIDFor(TypeCodex, rootA)
	if err != nil {
		t.Fatal(err)
	}
	if idA1 != idA2 {
		t.Fatalf("instance ID is not stable: %q vs %q", idA1, idA2)
	}
	if idA1 == idB {
		t.Fatalf("different roots produced the same instance ID %q", idA1)
	}
	if idA1 == idOtherType {
		t.Fatalf("different agent types produced the same instance ID %q", idA1)
	}
}

func TestRegisterIsIdempotentAndRejectsConflicts(t *testing.T) {
	root := t.TempDir()
	registry := New()
	first, err := registry.Register(Registration{AgentType: TypePi, AdapterName: "pi", SourceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	second, err := registry.Register(Registration{AgentType: TypePi, AdapterName: "pi", SourceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("idempotent register returned different identities: %+v / %+v", first, second)
	}
	if _, err := registry.Register(Registration{AgentType: TypePi, AdapterName: "pi-clone", SourceRoot: root}); err == nil {
		t.Fatal("adapter name mismatch should be rejected")
	}
	// A distinct agent type may read the same source root and remains a separate instance.
	if _, err := registry.Register(Registration{AgentType: "custom", AdapterName: "custom", SourceRoot: root}); err != nil {
		t.Fatalf("distinct agent type at the same root should be accepted: %v", err)
	}
	if id, ok := registry.InstanceFor(TypePi, root); !ok || id != first.InstanceID {
		t.Fatalf("InstanceFor failed: %q, %v", id, ok)
	}
	if _, ok := registry.Resolve(first.InstanceID); !ok {
		t.Fatal("Resolve failed for registered instance")
	}
	if len(registry.Identities()) != 2 {
		t.Fatalf("identities = %d, want 2", len(registry.Identities()))
	}
}

func TestRegisterRejectsRelativeRoot(t *testing.T) {
	if _, err := New().Register(Registration{AgentType: TypeCursor, AdapterName: string(TypeCursor), SourceRoot: "relative/path"}); err == nil {
		t.Fatal("relative source root should be rejected")
	}
}

func TestBindSessionDistinguishesInstancesAndSources(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	registry := New()
	identityA, err := registry.Register(Registration{AgentType: TypeCodex, AdapterName: string(TypeCodex), SourceRoot: rootA})
	if err != nil {
		t.Fatal(err)
	}
	identityB, err := registry.Register(Registration{AgentType: TypeCodex, AdapterName: string(TypeCodex), SourceRoot: rootB})
	if err != nil {
		t.Fatal(err)
	}
	ref := contract.SessionRef{AgentID: string(TypeCodex), SessionID: "session-1", SourceID: filepath.Join(rootA, "session.jsonl")}
	binding, err := registry.BindSession(identityA.InstanceID, ref)
	if err != nil {
		t.Fatal(err)
	}
	if binding.InstanceID != identityA.InstanceID {
		t.Fatalf("unexpected binding: %+v", binding)
	}
	if _, err := registry.BindSession(identityB.InstanceID, ref); !errors.Is(err, contract.ErrSourceChanged) {
		t.Fatalf("instance move error = %v, want ErrSourceChanged", err)
	}
	changed := ref
	changed.SourceID = filepath.Join(rootA, "other.jsonl")
	if _, err := registry.BindSession(identityA.InstanceID, changed); !errors.Is(err, contract.ErrSourceChanged) {
		t.Fatalf("source rewrite error = %v, want ErrSourceChanged", err)
	}
	if got, ok := registry.SessionBinding(ref.AgentID, ref.SessionID); !ok || got.SourceID != ref.SourceID {
		t.Fatalf("original binding was overwritten: %+v, %v", got, ok)
	}
}

func TestBindSessionRejectsAgentMismatch(t *testing.T) {
	root := t.TempDir()
	registry := New()
	identity, err := registry.Register(Registration{AgentType: TypePi, AdapterName: string(TypePi), SourceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	ref := contract.SessionRef{AgentID: string(TypeCodex), SessionID: "session-1", SourceID: filepath.Join(root, "session.jsonl")}
	if _, err := registry.BindSession(identity.InstanceID, ref); err == nil {
		t.Fatal("agent mismatch should be rejected")
	}
	if _, err := registry.BindSession("unregistered", contract.SessionRef{AgentID: string(TypePi), SessionID: "s", SourceID: filepath.Join(root, "s.jsonl")}); err == nil {
		t.Fatal("unregistered instance should be rejected")
	}
}
