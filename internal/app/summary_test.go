package app

import (
	"context"
	"strings"
	"testing"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
)

type summaryModelStub struct{}

func (m *summaryModelStub) Extract(context.Context, string) (*domain.ExtractionResult, Usage, error) {
	return &domain.ExtractionResult{}, Usage{}, nil
}
func (m *summaryModelStub) Compare(context.Context, string, string) (domain.ResolutionKind, Usage, error) {
	return domain.ResolutionNew, Usage{}, nil
}
func (m *summaryModelStub) ExtractEntities(context.Context, string) ([]domain.Entity, Usage, error) {
	return nil, Usage{}, nil
}
func (m *summaryModelStub) Answer(context.Context, string, []string) (string, Usage, error) {
	return "", Usage{}, nil
}
func (m *summaryModelStub) Judge(context.Context, string, string, string) (bool, Usage, error) {
	return false, Usage{}, nil
}
func (m *summaryModelStub) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	if strings.Contains(prompt, "D1:3") {
		return `{"facts":[{"content":"Alice adopted a greyhound in March 2023","dia_ids":["D1:3"]}]}`, nil
	}
	return `{"facts":[{"content":"Bob loves painting sunsets","dia_ids":["D2:5"]}]}`, nil
}

// TestSummaryServiceGenerateAndSearch verifies the full formation path:
// dialogue turns -> LLM distillation -> persisted summaries -> scoped FTS search.
func TestSummaryServiceGenerateAndSearch(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil { t.Fatal(err) }
	defer store.Close()

	svc := NewSummaryService(&summaryModelStub{}, store, UUID)
	turns := []SummaryTurn{
		{Speaker: "Alice", DiaID: "D1:3", Text: "I adopted a greyhound last week", SessionDate: "1 March 2023"},
		{Speaker: "Bob", DiaID: "D2:5", Text: "I love painting sunsets", SessionDate: "2 March 2023"},
	}

	n, err := svc.Generate(ctx, "proj", "conv-s", turns)
	if err != nil { t.Fatal(err) }
	if n != 2 { t.Fatalf("generated %d summaries, want 2", n) }

	hits, err := store.Summaries().Search(ctx, "greyhound", "proj/Alice", "conv-s", 10)
	if err != nil { t.Fatal(err) }
	if len(hits) != 1 || len(hits[0].DiaIDs) == 0 || hits[0].DiaIDs[0] != "D1:3" {
		t.Errorf("unexpected hits: %+v", hits)
	}

	// Scope isolation: Bob's scope must not see Alice's summary.
	bobHits, err := store.Summaries().Search(ctx, "greyhound", "proj/Bob", "conv-s", 10)
	if err != nil { t.Fatal(err) }
	if len(bobHits) != 0 {
		t.Errorf("scope leak: %d summaries", len(bobHits))
	}
}

func TestStripSummaryFences(t *testing.T) {
	cases := map[string]string{
		"```json\n{\"facts\":[]}\n```": `{"facts":[]}`,
		"prefix {\"a\":1} suffix":      `{"a":1}`,
	}
	for in, want := range cases {
		if got := stripSummaryFences(in); got != want {
			t.Errorf("stripSummaryFences(%q) = %q, want %q", in, got, want)
		}
	}
}
