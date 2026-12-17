package memoryintel

import (
	"testing"
	"time"

	"hippora/internal/core/domain"
)

func dedupMem(id, typ, content string, entities ...string) domain.Memory {
	return domain.Memory{
		ID: domain.MemoryID(id), Type: typ, Content: content, Entities: entities,
		Importance: 0.7, Confidence: 0.8, Status: domain.MemoryActive,
	}
}

func timePtr(t time.Time) *time.Time { return &t }

// dedupFixtures is the labeled set for MEM-003: true paraphrases must merge,
// similar-but-different facts must not.
var dedupFixtures = []struct {
	name      string
	a, b      domain.Memory
	want      DedupVerdict
	wantGuard string // a reason label that must be present for a false-merge guard
}{
	{
		name: "identical content and source paraphrase",
		a:    dedupMem("d1", TypeProjectFact, "The service uses SQLite WAL.", "SQLite"),
		b:    dedupMem("d2", "fact", "The service uses SQLite in WAL mode.", "SQLite"),
		want: DedupDuplicate,
	},
	{
		name: "same fact from a second source",
		a:    dedupMem("d3", TypeProjectFact, "Deploy uses Go 1.27."),
		b:    dedupMem("d4", TypeProjectFact, "The deploy uses Go 1.27."),
		want: DedupDuplicate,
	},
	{
		name:      "same subject different preference value",
		a:         dedupMem("d5", TypeUserPreference, "Alice prefers tea.", "Alice"),
		b:         dedupMem("d6", TypeUserPreference, "Alice prefers coffee.", "Alice"),
		want:      DedupDistinct,
		wantGuard: "different_attribute_value",
	},
	{
		name:      "same service different port number",
		a:         dedupMem("d7", TypeProjectFact, "The service uses port 5432.", "service"),
		b:         dedupMem("d8", TypeProjectFact, "The service uses port 3306.", "service"),
		want:      DedupDistinct,
		wantGuard: "different_attribute_value",
	},
	{
		name:      "different subjects same statement shape",
		a:         dedupMem("d9", TypeProjectFact, "Project Atlas uses SQLite.", "Atlas"),
		b:         dedupMem("d10", TypeProjectFact, "Project Atlas uses SQLite.", "Borealis"),
		want:      DedupDistinct,
		wantGuard: "different_subject_entities",
	},
	{
		name:      "negated counterpart",
		a:         dedupMem("d11", TypeProjectFact, "The service supports OAuth."),
		b:         dedupMem("d12", TypeProjectFact, "The service does not support OAuth."),
		want:      DedupDistinct,
		wantGuard: "negation_mismatch",
	},
	{
		name: "same words in disjoint validity windows",
		a: func() domain.Memory {
			m := dedupMem("d13", TypeProjectFact, "Release 1.0 uses SQLite.", "release")
			m.ValidFrom = timePtr(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
			m.ValidUntil = timePtr(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC))
			return m
		}(),
		b: func() domain.Memory {
			m := dedupMem("d14", TypeProjectFact, "Release 1.0 uses SQLite.", "release")
			m.ValidFrom = timePtr(time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC))
			return m
		}(),
		want:      DedupDistinct,
		wantGuard: "disjoint_validity_window",
	},
	{
		name:      "different canonical types",
		a:         dedupMem("d15", TypeProjectFact, "Use SQLite for local storage."),
		b:         dedupMem("d16", TypeDecision, "Use SQLite for local storage."),
		want:      DedupDistinct,
		wantGuard: "different_canonical_type",
	},
	{
		name: "moderate overlap without discriminating signal",
		a:    dedupMem("d17", TypeProjectFact, "The service uses SQLite WAL."),
		b:    dedupMem("d18", TypeProjectFact, "The service writes SQLite WAL."),
		want: DedupNeedsReview,
	},
}

func TestEvaluateDedupLabeledFixtures(t *testing.T) {
	for _, tc := range dedupFixtures {
		t.Run(tc.name, func(t *testing.T) {
			got := EvaluateDedup(tc.a, tc.b)
			if got.Verdict != tc.want {
				t.Fatalf("verdict = %s (score %.2f, reasons %v), want %s", got.Verdict, got.Score, got.Reasons, tc.want)
			}
			if got.Score < 0 || got.Score > 1 {
				t.Fatalf("score out of range: %.2f", got.Score)
			}
			if tc.wantGuard != "" {
				found := false
				for _, r := range got.Reasons {
					if r == tc.wantGuard {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing guard reason %q in %v", tc.wantGuard, got.Reasons)
				}
			}
		})
	}
}

func TestEvaluateDedupSymmetricAndDeterministic(t *testing.T) {
	a := dedupMem("x", TypeProjectFact, "The service uses SQLite WAL.", "SQLite")
	b := dedupMem("y", "fact", "The service uses SQLite in WAL mode.", "SQLite")
	first := EvaluateDedup(a, b)
	again := EvaluateDedup(a, b)
	reversed := EvaluateDedup(b, a)
	if first.Verdict != again.Verdict || first.Score != again.Score {
		t.Fatalf("not deterministic: %+v vs %+v", first, again)
	}
	if first.Verdict != reversed.Verdict || first.Score != reversed.Score {
		t.Fatalf("not symmetric: %+v vs %+v", first, reversed)
	}
	if len(first.Reasons) == 0 {
		t.Fatal("evaluation must be explainable")
	}
}

func TestFactKeyGroupsValueAlternativesButNotDifferentSubjects(t *testing.T) {
	oldFact := dedupMem("f1", TypeProjectFact, "Alice uses SQLite.", "Alice")
	newFact := dedupMem("f2", TypeProjectFact, "Alice uses PostgreSQL.", "Alice")
	if FactKey(oldFact) != FactKey(newFact) {
		t.Fatalf("alternative values must share a fact slot: %q vs %q", FactKey(oldFact), FactKey(newFact))
	}
	otherSubject := dedupMem("f3", TypeProjectFact, "Bob uses SQLite.", "Bob")
	if FactKey(oldFact) == FactKey(otherSubject) {
		t.Fatalf("different subjects must not share a fact slot: %q", FactKey(oldFact))
	}
	otherPredicate := dedupMem("f4", TypeUserPreference, "Alice prefers SQLite.", "Alice")
	if FactKey(oldFact) == FactKey(otherPredicate) {
		t.Fatalf("different predicates must not share a fact slot: %q", FactKey(oldFact))
	}
}
