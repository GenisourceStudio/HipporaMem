package memoryintel

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"hippora/internal/core/domain"
)

func TestResolveTypeCanonicalAliasesAndBoundaries(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: TypeProjectFact, want: TypeProjectFact, ok: true},
		{raw: "  USER_PREFERENCE ", want: TypeUserPreference, ok: true},
		{raw: "lesson-learned", want: TypeLessonLearned, ok: true},
		{raw: "fact", want: TypeProjectFact, ok: true},
		{raw: "semantic", want: TypeProjectFact, ok: true},
		{raw: "project_goal", want: TypeGoal, ok: true},
		{raw: "episodic", want: TypeImportantEvent, ok: true},
		{raw: "", ok: false},
		{raw: "   ", ok: false},
		{raw: "unregistered", ok: false},
		{raw: "vibe", ok: false},
		{raw: "../../etc/passwd", ok: false},
	}
	for _, tc := range cases {
		got, err := ResolveType(tc.raw)
		if tc.ok {
			if err != nil || got != tc.want {
				t.Errorf("ResolveType(%q) = %q, %v; want %q, nil", tc.raw, got, err, tc.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("ResolveType(%q) = %q; want rejection", tc.raw, got)
		} else if !strings.Contains(err.Error(), "unknown memory type") && !strings.Contains(err.Error(), "empty") {
			t.Errorf("ResolveType(%q) unexpected error: %v", tc.raw, err)
		}
	}
}

func TestCanonicalTypesIsSortedClosedVocabulary(t *testing.T) {
	got := CanonicalTypes()
	if !sort.StringsAreSorted(got) {
		t.Fatalf("CanonicalTypes not sorted: %v", got)
	}
	if len(got) != len(canonicalTypes) {
		t.Fatalf("CanonicalTypes len = %d, want %d", len(got), len(canonicalTypes))
	}
	for _, typ := range got {
		if !IsCanonicalType(typ) {
			t.Errorf("%q reported canonical but IsCanonicalType is false", typ)
		}
		if _, err := ResolveType(typ); err != nil {
			t.Errorf("ResolveType(%q) failed: %v", typ, err)
		}
	}
}

func TestEvolveTypeExplicitRulesOnlyAndDeterministic(t *testing.T) {
	rules := DefaultEvolutionRules()
	for _, rule := range rules {
		if err := rule.Validate(); err != nil {
			t.Fatalf("default rule invalid: %v", err)
		}
	}

	allowed := []struct{ from, to string }{
		{TypeProgress, TypeProjectFact},
		{TypeTask, TypeProgress},
		{TypeBug, TypeLessonLearned},
		{TypeImportantEvent, TypeExperience},
		{TypePersonalContext, TypeUserPreference},
		// aliases and normalization work on both sides
		{"progress_update", "fact"},
		// identity is always allowed without a rule
		{TypeGoal, TypeGoal},
	}
	for _, tc := range allowed {
		got, err := EvolveType(tc.from, tc.to, rules)
		if err != nil {
			t.Errorf("EvolveType(%q,%q) rejected: %v", tc.from, tc.to, err)
			continue
		}
		want, _ := ResolveType(tc.to)
		if got != want {
			t.Errorf("EvolveType(%q,%q) = %q, want %q", tc.from, tc.to, got, want)
		}
	}

	denied := [][2]string{
		{TypeProjectFact, TypeDecision},
		{TypeGoal, TypeProjectFact},
		{TypeTask, TypeGoal},
		{"unregistered", TypeGoal},
		{TypeGoal, "made_up"},
	}
	for _, tc := range denied {
		if _, err := EvolveType(tc[0], tc[1], rules); err == nil {
			t.Errorf("EvolveType(%q,%q) should be rejected", tc[0], tc[1])
		}
	}

	// Rule order must not change the decision.
	reversed := append([]EvolutionRule(nil), rules...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	a, errA := EvolveType(TypeBug, TypeLessonLearned, rules)
	b, errB := EvolveType(TypeBug, TypeLessonLearned, reversed)
	if a != b || (errA == nil) != (errB == nil) {
		t.Fatalf("rule order changed result: (%q,%v) vs (%q,%v)", a, errA, b, errB)
	}

	// An invalid explicit rule must be reported rather than silently ignored.
	if _, err := EvolveType(TypeBug, TypeLessonLearned, []EvolutionRule{{From: "bogus", To: TypeLessonLearned}}); err == nil {
		t.Fatal("invalid evolution rule must be reported")
	}
}

func TestNormalizeCandidateTypePreservesOtherFields(t *testing.T) {
	in := domain.MemoryCandidate{
		Type: "fact", Content: "The service uses SQLite WAL.", Confidence: 0.9, Importance: 0.7,
		Tags: []string{"db"}, Entities: []string{"SQLite"}, Metadata: map[string]string{"k": "v"},
		SourceRefs: []string{"session/1"},
	}
	got, err := NormalizeCandidateType(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != TypeProjectFact {
		t.Fatalf("type = %q, want %q", got.Type, TypeProjectFact)
	}
	if got.Content != in.Content || !reflect.DeepEqual(got.Tags, in.Tags) || !reflect.DeepEqual(got.Entities, in.Entities) || !reflect.DeepEqual(got.SourceRefs, in.SourceRefs) || !reflect.DeepEqual(got.Metadata, in.Metadata) {
		t.Fatalf("candidate fields not preserved: %+v", got)
	}
	if in.Type != "fact" {
		t.Fatalf("input was mutated: %q", in.Type)
	}
	if _, err := NormalizeCandidateType(domain.MemoryCandidate{Type: "unknown", Content: "x"}); err == nil {
		t.Fatal("unknown candidate type must be rejected")
	}
}
