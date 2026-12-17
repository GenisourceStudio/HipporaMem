package evidence

import (
	"context"
	"strings"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/extensions"
)

func TestStoreCRUDAndIsolationByMemory(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	records := []Record{
		{ID: "e2", MemoryID: "m1", SourceRef: "agent://s/1#2", Role: "supports", Credibility: 0.8, Excerpt: "short label"},
		{ID: "e1", MemoryID: "m1", SourceRef: "agent://s/1#1", Role: "context", Credibility: 0.5},
		{ID: "e3", MemoryID: "m2", SourceRef: "agent://s/2#1", Role: "contradicts", Credibility: 0.6},
	}
	for _, r := range records {
		if err := s.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ListByMemory(ctx, "m1")
	if err != nil || len(got) != 2 || got[0].ID != "e1" {
		t.Fatalf("m1 evidence = %+v err=%v", got, err)
	}
	got2, _ := s.ListByMemory(ctx, "m2")
	if len(got2) != 1 || got2[0].ID != "e3" {
		t.Fatalf("m2 evidence = %+v", got2)
	}
	if err := s.Delete(ctx, "e3"); err != nil {
		t.Fatal(err)
	}
	got2, _ = s.ListByMemory(ctx, "m2")
	if len(got2) != 0 {
		t.Fatalf("evidence after delete = %+v", got2)
	}
}

func TestRecordValidationRejectsRawSessionLikeExcerpt(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat("user said this and that ", 100)
	r := Record{ID: "e", MemoryID: domain.MemoryID("m"), SourceRef: "agent://s#1", Excerpt: long, Role: "context", Credibility: 0.5}
	if err := NewStore().Put(ctx, r); err == nil {
		t.Fatal("raw-session-like excerpt must be rejected")
	}
	// valid role/credibility validation
	r.Excerpt = "short"
	r.Role = "unknown"
	if err := NewStore().Put(ctx, r); err == nil {
		t.Fatal("invalid role must fail")
	}
	r.Role = "supports"
	r.Credibility = 1.5
	if err := NewStore().Put(ctx, r); err == nil {
		t.Fatal("invalid credibility must fail")
	}
}

func TestEvidenceExtensionContractRequiresCoreRead(t *testing.T) {
	c := Contract(&fakeLifecycle{})
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cap := range c.Capabilities {
		if cap == extensions.CapabilityEvidence {
			found = true
		}
	}
	if !found {
		t.Fatal("evidence capability missing from contract")
	}
}

type fakeLifecycle struct{}

func (*fakeLifecycle) Initialize(context.Context) error { return nil }
func (*fakeLifecycle) Start(context.Context) error      { return nil }
func (*fakeLifecycle) Stop(context.Context) error       { return nil }
