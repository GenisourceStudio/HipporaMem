package memoryquality

import (
	"testing"
	"time"

	"hippora/internal/core/domain"
)

func TestScoreMemoryExplainableAndDeterministic(t *testing.T) {
	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)
	rich := domain.Memory{ID: "m-rich", Type: "decision", Content: "A detailed decision with concrete numbers and dates and a clear rationale for future agents.", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .8, Confidence: .9, Status: domain.MemoryActive, Tags: []string{"arch"}, Entities: []string{"SQLite"}, Metadata: map[string]string{"k": "v"}, SourceRef: "agent://s/1", SourceRefs: []string{"agent://s/1", "agent://s/2"}, ValidFrom: &from, CreatedAt: from, UpdatedAt: now}
	poor := domain.Memory{ID: "m-poor", Type: "fact", Content: "x", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .1, Confidence: .99, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now}
	a := ScoreMemory(rich)
	b := ScoreMemory(rich)
	if a.Overall != b.Overall || a.Dimensions != b.Dimensions || len(a.Signals) != len(b.Signals) {
		t.Fatalf("scoring is not deterministic: %+v vs %+v", a, b)
	}
	if a.Overall <= b2Overall(poor) {
		t.Fatalf("rich score %.3f <= poor %.3f", a.Overall, ScoreMemory(poor).Overall)
	}
	if a.Dimensions.SourceAttribution != 1 || a.Dimensions.TemporalClarity != 1 {
		t.Fatalf("rich dims = %+v", a.Dimensions)
	}
	if len(a.Signals) == 0 {
		t.Fatal("signals must be non-empty")
	}
	p := ScoreMemory(poor)
	if p.Dimensions.SourceAttribution != 0 {
		t.Fatalf("poor source dim = %v", p.Dimensions.SourceAttribution)
	}
	found := false
	for _, sig := range p.Signals {
		if sig == "no_source_ref" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing explanation signal: %v", p.Signals)
	}
}

func b2Overall(m domain.Memory) float64 { return ScoreMemory(m).Overall }

func TestSummarize(t *testing.T) {
	scores := []Score{{Overall: .8}, {Overall: .2}, {Overall: .5}}
	a := Summarize(scores)
	if a.Memories != 3 || a.LowQuality != 1 || a.MinOverall != .2 || a.MaxOverall != .8 {
		t.Fatalf("aggregate = %+v", a)
	}
	if a.MeanOverall < .49 || a.MeanOverall > .51 {
		t.Fatalf("mean = %v", a.MeanOverall)
	}
}
