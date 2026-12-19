package memoryintel

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions/evidence"
)

func conflictMem(id, typ, content, source string, entities ...string) domain.Memory {
	t := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return domain.Memory{
		ID: domain.MemoryID(id), Type: typ, Content: content,
		Scope:    domain.Scope{Type: domain.ScopeProject, ID: "p1"},
		Entities: entities, SourceRef: source, SourceRefs: []string{source},
		Importance: 0.7, Confidence: 0.8, Status: domain.MemoryActive,
		CreatedAt: t, UpdatedAt: t,
	}
}

func ev(id string, memoryID domain.MemoryID, ref, role string) evidence.Record {
	return evidence.Record{
		ID: id, MemoryID: memoryID, SourceRef: ref, Role: role, Credibility: 0.8,
	}
}

func TestDetectConflictsPreservesBothSidesAndEvidence(t *testing.T) {
	a := conflictMem("m-left", TypeUserPreference, "Alice prefers tea.", "session/1", "Alice")
	b := conflictMem("m-right", TypeUserPreference, "Alice prefers coffee.", "session/2", "Alice")
	records := []evidence.Record{
		ev("e1", a.ID, "session/shared", roleSupports),
		ev("e2", a.ID, "session/only-a", roleSupports),
		ev("e3", b.ID, "session/shared", roleContradicts),
		ev("e4", b.ID, "session/only-b", roleSupports),
		ev("e5", b.ID, "session/only-b-2", "context"),
	}
	conflicts, err := DetectConflicts([]domain.Memory{a, b}, records)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("want 1 conflict, got %d: %+v", len(conflicts), conflicts)
	}
	c := conflicts[0]
	if c.ID != "conflict:m-left:m-right" {
		t.Errorf("conflict ID = %q", c.ID)
	}
	if c.Reason != "contradicting_evidence_from_shared_source" {
		t.Errorf("reason = %q", c.Reason)
	}
	if c.Left.Memory.ID != a.ID || c.Right.Memory.ID != b.ID {
		t.Fatalf("both sides must be preserved: %+v", c)
	}
	if len(c.Left.Supporting) != 2 || len(c.Left.Contradicting) != 0 {
		t.Errorf("left evidence = %+v", c.Left)
	}
	if len(c.Right.Supporting) != 1 || len(c.Right.Contradicting) != 1 {
		t.Errorf("right evidence = %+v", c.Right)
	}
	if len(c.Right.Context) != 1 {
		t.Errorf("context evidence must be preserved: %+v", c.Right)
	}
	// Repeated detection must be deterministic.
	again, err := DetectConflicts([]domain.Memory{a, b}, records)
	if err != nil || len(again) != 1 || !reflect.DeepEqual(again[0], c) {
		t.Fatalf("detection not deterministic: %+v, %v", again, err)
	}
}

func TestDetectConflictsAttributeValueWithoutEvidence(t *testing.T) {
	a := conflictMem("p-a", TypeProjectFact, "The service uses port 5432.", "session/a", "service")
	b := conflictMem("p-b", TypeProjectFact, "The service uses port 3306.", "session/b", "service")
	conflicts, err := DetectConflicts([]domain.Memory{a, b}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].Reason != "same_predicate_different_value" {
		t.Fatalf("want one attribute-value conflict, got %+v", conflicts)
	}
	if len(conflicts[0].Left.Supporting) != 0 || len(conflicts[0].Right.Supporting) != 0 {
		t.Fatal("absent evidence must not be fabricated")
	}
}

func TestDetectConflictsSkipsUnrelatedAndSupportOnlyFacts(t *testing.T) {
	a := conflictMem("u-a", TypeProjectFact, "The service uses SQLite.", "session/a", "service")
	b := conflictMem("u-b", TypeUserPreference, "Alice prefers tea.", "session/b", "Alice")
	if got, err := DetectConflicts([]domain.Memory{a, b}, nil); err != nil || len(got) != 0 {
		t.Fatalf("unrelated facts must not conflict: %+v, %v", got, err)
	}

	sameA := conflictMem("s-a", TypeProjectFact, "The service uses SQLite WAL.", "session/x", "service")
	sameB := conflictMem("s-b", TypeProjectFact, "The service uses SQLite WAL.", "session/y", "service")
	supportOnly := []evidence.Record{
		ev("s1", sameA.ID, "session/shared", roleSupports),
		ev("s2", sameB.ID, "session/shared", roleSupports),
	}
	if got, err := DetectConflicts([]domain.Memory{sameA, sameB}, supportOnly); err != nil || len(got) != 0 {
		t.Fatalf("shared support evidence is not a conflict: %+v, %v", got, err)
	}

	if _, err := DetectConflicts(nil, []evidence.Record{ev("bad", "m", "session/1", "bogus")}); err == nil {
		t.Fatal("invalid evidence must be rejected")
	}
}

func TestBuildConflictRequestIsReviewOnly(t *testing.T) {
	a := conflictMem("r-a", TypeUserPreference, "Alice prefers tea.", "session/1", "Alice")
	b := conflictMem("r-b", TypeUserPreference, "Alice prefers coffee.", "session/2", "Alice")
	cs, err := DetectConflicts([]domain.Memory{a, b}, nil)
	if err != nil || len(cs) != 1 {
		t.Fatalf("setup: %+v, %v", cs, err)
	}
	meta := ReviewMeta{PlanID: "plan-1", Fingerprint: "fp-1", IdempotencyKey: "idem-1"}
	req, err := BuildConflictRequest(cs[0], meta)
	if err != nil {
		t.Fatal(err)
	}
	if req.Action != domain.ConsolidationConflict {
		t.Errorf("action = %q, want conflict", req.Action)
	}
	if req.Proposed != nil || req.SurvivorID != "" || len(req.Relations) != 0 {
		t.Fatalf("conflict request must carry no mutation: %+v", req)
	}
	if len(req.Targets) != 2 || !req.Targets[0].ExpectedUpdatedAt.Equal(a.UpdatedAt) {
		t.Fatalf("targets must be revision-pinned: %+v", req.Targets)
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("conflict request must be a valid Core request: %v", err)
	}
	if _, err := BuildConflictRequest(cs[0], ReviewMeta{PlanID: "", Fingerprint: "f", IdempotencyKey: "i"}); err == nil {
		t.Fatal("missing plan ID must be rejected")
	}

	noRevision := conflictMem("no-rev", TypeUserPreference, "Alice prefers tea.", "session/1", "Alice")
	noRevision.UpdatedAt, noRevision.CreatedAt = time.Time{}, time.Time{}
	broken := cs[0]
	broken.Left.Memory = noRevision
	if _, err := BuildConflictRequest(broken, meta); err == nil {
		t.Fatal("unpinned memory must be rejected")
	}
}

func TestBuildReviewRequestRequiresExplicitDecision(t *testing.T) {
	a := conflictMem("v-a", TypeUserPreference, "Alice prefers tea.", "session/1", "Alice")
	b := conflictMem("v-b", TypeUserPreference, "Alice prefers coffee.", "session/2", "Alice")
	cs, _ := DetectConflicts([]domain.Memory{a, b}, nil)
	c := cs[0]
	meta := ReviewMeta{PlanID: "plan", Fingerprint: "fp", IdempotencyKey: "idem"}
	outcome := func(d ReviewDecision) ReviewOutcome {
		return ReviewOutcome{
			ConflictID: c.ID, Decision: d, Reviewer: "human-1", Reason: "reviewed source trust",
			DecidedAt: time.Now().UTC(),
		}
	}

	keepBoth, err := BuildReviewRequest(c, outcome(ReviewKeepBoth), meta)
	if err != nil {
		t.Fatal(err)
	}
	if keepBoth.Action != domain.ConsolidationRelate || len(keepBoth.Relations) != 1 || keepBoth.Relations[0].Type != domain.RelationContradicts || keepBoth.Proposed != nil {
		t.Fatalf("keep_both must relate without overwrite: %+v", keepBoth)
	}

	keepLeft, err := BuildReviewRequest(c, outcome(ReviewKeepLeft), meta)
	if err != nil {
		t.Fatal(err)
	}
	if keepLeft.Action != domain.ConsolidationMerge || keepLeft.SurvivorID != a.ID || keepLeft.Proposed == nil {
		t.Fatalf("keep_left must merge with left survivor: %+v", keepLeft)
	}
	if !strings.Contains(strings.Join(keepLeft.Proposed.SourceRefs, ","), "session/2") {
		t.Fatalf("merge must preserve losing side source refs: %+v", keepLeft.Proposed.SourceRefs)
	}

	keepRight, err := BuildReviewRequest(c, outcome(ReviewKeepRight), meta)
	if err != nil {
		t.Fatal(err)
	}
	if keepRight.SurvivorID != b.ID {
		t.Fatalf("keep_right survivor = %q", keepRight.SurvivorID)
	}

	more, err := BuildReviewRequest(c, outcome(ReviewNeedsMoreEvidence), meta)
	if err != nil || more.Action != domain.ConsolidationConflict {
		t.Fatalf("needs_more_evidence must stay in review: %+v, %v", more, err)
	}

	for _, bad := range []ReviewOutcome{
		{ConflictID: c.ID, Decision: ReviewKeepBoth, Reason: "r", DecidedAt: time.Now()},
		{ConflictID: c.ID, Decision: ReviewKeepBoth, Reviewer: "u", DecidedAt: time.Now()},
		{ConflictID: c.ID, Decision: "auto", Reviewer: "u", Reason: "r", DecidedAt: time.Now()},
		{ConflictID: "other", Decision: ReviewKeepBoth, Reviewer: "u", Reason: "r", DecidedAt: time.Now()},
	} {
		if _, err := BuildReviewRequest(c, bad, meta); err == nil {
			t.Fatalf("review outcome without explicit identity/reason must be rejected: %+v", bad)
		}
	}
}
