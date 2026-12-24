package lineage

import (
	"context"
	"testing"
	"time"

	core "hippora/internal/core/domain"
)

func TestLineageAppendAndQueryByDerived(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	r1, err := Build("plan-1", "fp1", "merge", "survivor", []core.MemoryID{"b", "a"}, "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := Build("plan-2", "fp2", "relate", "survivor", []core.MemoryID{"a", "c"}, "2026-01-02T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Append(ctx, r1); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(ctx, r2); err != nil {
		t.Fatal(err)
	}
	got, err := s.ByDerived(ctx, "survivor")
	if err != nil || len(got) != 2 {
		t.Fatalf("lineage = %+v err=%v", got, err)
	}
	if got[0].SourceMemories[0] != "a" {
		t.Fatalf("sources not sorted/deduped: %v", got[0].SourceMemories)
	}
	if got[0].PlanID != "plan-1" || got[1].PlanID != "plan-2" {
		t.Fatalf("plan IDs = %s %s", got[0].PlanID, got[1].PlanID)
	}
	// deep copy
	got[0].SourceMemories[0] = "mutated"
	fresh, _ := s.ByDerived(ctx, "survivor")
	if fresh[0].SourceMemories[0] != "a" {
		t.Fatal("store aliased returned record")
	}
}

func TestLineageValidation(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if _, err := Build("p", "fp", "merge", "", []core.MemoryID{"a"}, time.Now().UTC().Format(time.RFC3339)); err == nil {
		t.Fatal("missing derived id must fail")
	}
	if _, err := Build("p", "fp", "merge", "d", nil, "t"); err == nil {
		t.Fatal("missing sources must fail")
	}
	r, _ := Build("p", "fp", "merge", "d", []core.MemoryID{"a", "a"}, "t")
	if err := s.Append(ctx, r); err == nil {
		t.Fatal("duplicate source must fail")
	}
	r, _ = Build("p", "fp", "merge", "d", []core.MemoryID{"a"}, "t")
	if err := s.Append(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(ctx, r); err == nil {
		t.Fatal("duplicate lineage id must fail")
	}
}
