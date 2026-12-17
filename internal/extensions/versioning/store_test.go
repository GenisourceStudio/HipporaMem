package versioning

import (
	"context"
	"testing"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions"
)

func snap(id string, mem domain.MemoryID, version int) Snapshot {
	return Snapshot{ID: id, MemoryID: mem, Version: version, Content: "content v" + string(rune('0'+version)), RecordedAt: time.Now().UTC()}
}

func TestVersionHistoryAppendOnlyAndOrdered(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if err := s.Append(ctx, snap("m:1", "m", 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(ctx, snap("m:2", "m", 2)); err != nil {
		t.Fatal(err)
	}
	history, err := s.History(ctx, "m")
	if err != nil || len(history) != 2 || history[0].Version != 1 || history[1].Version != 2 {
		t.Fatalf("history = %+v err=%v", history, err)
	}
	latest, ok, err := s.Latest(ctx, "m")
	if err != nil || !ok || latest.Version != 2 {
		t.Fatalf("latest = %+v ok=%v err=%v", latest, ok, err)
	}
	// duplicate id and non-increasing version rejected
	if err := s.Append(ctx, snap("m:1", "m", 3)); err == nil {
		t.Fatal("duplicate snapshot id must fail")
	}
	if err := s.Append(ctx, snap("m:3", "m", 2)); err == nil {
		t.Fatal("non-increasing version must fail")
	}
}

func TestRecordFromCoreIsDecoupled(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	m := domain.Memory{ID: "core-1", Type: "fact", Content: "original", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"},
		Importance: .5, Confidence: .8, Status: domain.MemoryActive, Tags: []string{"a"}, Entities: []string{"e"},
		Metadata: map[string]string{"k": "v"}, SourceRef: "agent://s#1"}
	if err := s.RecordFromCore(ctx, m, 1, "created"); err != nil {
		t.Fatal(err)
	}
	// Mutate the Core memory; the recorded snapshot must not change.
	m.Content = "mutated"
	m.Tags[0] = "changed"
	m.Metadata["k"] = "changed"
	history, _ := s.History(ctx, "core-1")
	if len(history) != 1 || history[0].Content != "original" || history[0].Tags[0] != "a" || history[0].Metadata["k"] != "v" {
		t.Fatalf("snapshot aliased Core state: %+v", history)
	}
}

func TestVersioningStoreValidationAndContract(t *testing.T) {
	ctx := context.Background()
	if err := NewStore().Append(ctx, Snapshot{ID: "x", MemoryID: "m", Version: 0, Content: "c", RecordedAt: time.Now()}); err == nil {
		t.Fatal("invalid version must fail")
	}
	c := Contract(&fakeLifecycle{})
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cap := range c.Capabilities {
		if cap == extensions.CapabilityVersioning {
			found = true
		}
	}
	if !found {
		t.Fatal("versioning capability missing")
	}
}

type fakeLifecycle struct{}

func (*fakeLifecycle) Initialize(context.Context) error { return nil }
func (*fakeLifecycle) Start(context.Context) error      { return nil }
func (*fakeLifecycle) Stop(context.Context) error       { return nil }
