package decisions

import (
	"context"
	"strings"
	"testing"
	"time"

	core "hippora/internal/core/domain"
)

func rec(id string, decided time.Time) Record {
	return Record{ID: id, Scope: core.Scope{Type: core.ScopeProject, ID: "p"}, Statement: "we chose SQLite WAL for local durability",
		Rationale: "measured WAL outperforms rollback journal under concurrent writes", Alternatives: []string{"rollback journal", "in-memory"},
		Outcome: OutcomeSucceeded, SourceRefs: []string{"agent://s#1"}, MemoryRefs: []core.MemoryID{"m1"},
		DecidedAt: decided, UpdatedAt: decided}
}

func TestDecisionHistoryByScopeAndSupersede(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	now := time.Now().UTC()
	if err := s.Add(ctx, rec("d2", now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(ctx, rec("d1", now)); err != nil {
		t.Fatal(err)
	}
	list, err := s.ByScope(ctx, core.Scope{Type: core.ScopeProject, ID: "p"})
	if err != nil || len(list) != 2 || list[0].ID != "d1" || list[1].ID != "d2" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if err := s.Supersede(ctx, "d1", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	r, _, _ := s.Get(ctx, "d1")
	if r.Outcome != OutcomeSuperseded {
		t.Fatalf("outcome = %s", r.Outcome)
	}
	if err := s.Supersede(ctx, "missing", now); err == nil {
		t.Fatal("unknown decision must fail")
	}
}

func TestDecisionValidationAndNoRawContent(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if err := s.Add(ctx, rec("d", time.Now().UTC())); err != nil {
		t.Fatalf("valid record rejected: %v", err)
	}
	if err := s.Add(ctx, rec("d", time.Now().UTC())); err == nil {
		t.Fatal("duplicate id must fail")
	}
	r := rec("d2", time.Now().UTC())
	r.Statement = strings.Repeat("raw session transcript ", 100)
	if err := s.Add(ctx, r); err == nil {
		t.Fatal("long statement (raw content) must fail")
	}
	r = rec("d3", time.Now().UTC())
	r.Alternatives = []string{"a", "a"}
	if err := s.Add(ctx, r); err == nil {
		t.Fatal("duplicate alternative must fail")
	}
	r = rec("d4", time.Now().UTC())
	r.Outcome = "unknown"
	if err := s.Add(ctx, r); err == nil {
		t.Fatal("invalid outcome must fail")
	}
}
