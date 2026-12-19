package dreaming

import (
	"context"
	"strings"
	"testing"
	"time"
)

func proposal(id string) Proposal {
	return Proposal{ID: id, ScopeID: "project-p", Kind: "merge", TargetIDs: []string{"m1", "m2"}, Rationale: "duplicate candidates share the same decision"}
}

func TestDreamingLifecycleReviewPauseRollback(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if err := s.Propose(ctx, proposal("d1")); err != nil {
		t.Fatal(err)
	}
	p, ok, _ := s.Get(ctx, "d1")
	if !ok || p.Status != StatusProposed {
		t.Fatalf("proposal = %+v", p)
	}
	if err := s.Transition(ctx, "d1", StatusPaused, "reviewer", "needs context"); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "d1", StatusProposed, "reviewer", "resumed"); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "d1", StatusApproved, "reviewer", "looks good"); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "d1", StatusApplied, "worker", "executed"); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "d1", StatusRolledBack, "reviewer", "reverted"); err != nil {
		t.Fatal(err)
	}
	p, _, _ = s.Get(ctx, "d1")
	if p.Status != StatusRolledBack {
		t.Fatalf("status = %s", p.Status)
	}
	events, _ := s.Events(ctx, "d1")
	if len(events) != 6 || events[0].To != StatusProposed || events[5].From != StatusApplied {
		t.Fatalf("events = %+v", events)
	}
	listed, _ := s.List(ctx, StatusRolledBack)
	if len(listed) != 1 || listed[0].ID != "d1" {
		t.Fatalf("list = %+v", listed)
	}
}

func TestDreamingRejectsInvalidTransitionsAndDuplicates(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if err := s.Propose(ctx, proposal("d2")); err != nil {
		t.Fatal(err)
	}
	if err := s.Propose(ctx, proposal("d2")); err == nil {
		t.Fatal("duplicate proposal id must fail")
	}
	if err := s.Transition(ctx, "d2", StatusApplied, "worker", "skip"); err == nil {
		t.Fatal("illegal transition must fail")
	}
	if err := s.Transition(ctx, "missing", StatusApproved, "r", "n"); err == nil {
		t.Fatal("unknown proposal must fail")
	}
	if err := s.Transition(ctx, "d2", StatusRejected, "r", "n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "d2", StatusProposed, "r", "n"); err == nil {
		t.Fatal("rejected is terminal")
	}
}

func TestDreamingValidationAndRawContentBoundary(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	p := proposal("d3")
	p.TargetIDs = []string{"m1", "m1"}
	if err := s.Propose(ctx, p); err == nil {
		t.Fatal("duplicate target must fail")
	}
	p = proposal("d3")
	p.Rationale = strings.Repeat("raw session text ", 100)
	if err := s.Propose(ctx, p); err == nil {
		t.Fatal("long rationale (raw content) must fail")
	}
	p = proposal("d3")
	p.Kind = "unknown"
	if err := s.Propose(ctx, p); err == nil {
		t.Fatal("invalid kind must fail")
	}
	// timestamps are set by Propose; direct validation still requires them
	p = proposal("d3")
	p.CreatedAt = time.Now()
	if err := p.Validate(); err == nil {
		t.Fatal("missing updated_at must fail")
	}
}
