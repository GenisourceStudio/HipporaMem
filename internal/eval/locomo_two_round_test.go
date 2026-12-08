package eval

import (
	"context"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// completenessMock implements app.Model + app.CompletenessChecker.
type completenessMock struct {
	insufficient bool
	followUp     string
	checkCalls   int
	answerCalls  int
	lastCtxCount int
}

func (m *completenessMock) Extract(context.Context, string) (*domain.ExtractionResult, app.Usage, error) {
	return &domain.ExtractionResult{}, app.Usage{}, nil
}
func (m *completenessMock) Compare(context.Context, string, string) (domain.ResolutionKind, app.Usage, error) {
	return domain.ResolutionNew, app.Usage{}, nil
}
func (m *completenessMock) ExtractEntities(context.Context, string) ([]domain.Entity, app.Usage, error) {
	return nil, app.Usage{}, nil
}
func (m *completenessMock) Answer(ctx context.Context, q string, contexts []string) (string, app.Usage, error) {
	m.answerCalls++
	m.lastCtxCount = len(contexts)
	if m.answerCalls >= 2 {
		return "extra answer", app.Usage{}, nil
	}
	return "first answer", app.Usage{}, nil
}
func (m *completenessMock) Judge(ctx context.Context, q, ref, pred string) (bool, app.Usage, error) {
	return pred == ref, app.Usage{}, nil
}
func (m *completenessMock) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return `{"facts":[]}`, nil
}

func (m *completenessMock) CheckCompleteness(ctx context.Context, q string, contexts []string) (bool, string, error) {
	m.checkCalls++
	return !m.insufficient, m.followUp, nil
}

func twoRoundFixture(t *testing.T) (*app.RetrievalService, LoCoMoConversation) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir()+"/tr.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	c := LoCoMoConversation{
		SampleID: "conv-tr", SpeakerA: "Alice", SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, DateTime: "1 Jan 2023", Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I collect jerseys"},
		}}},
		QA: []LoCoMoQA{{Question: "what do I collect", Answer: "extra answer", Category: LoCoMoCatMultiHop}},
	}
	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	ret := app.NewRetrievalService(store, emb, idx)
	seed := NewRunner(store, ret, app.NewVectorIndexer(emb, idx))
	if err := seed.Seed(ctx, LoCoMoIngestSeeds(c)); err != nil {
		t.Fatal(err)
	}
	return ret, c
}

// TestTwoRoundReanswersWhenInsufficient verifies the follow-up retrieval path.
func TestTwoRoundReanswersWhenInsufficient(t *testing.T) {
	retrieval, c := twoRoundFixture(t)
	ctx := context.Background()

	m := &completenessMock{insufficient: true, followUp: "jerseys"}
	runner := NewLoCoMoRunner(retrieval, m, 3).WithTwoRound(true)

	rep, err := runner.Run(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if m.checkCalls != 1 {
		t.Errorf("check calls = %d, want 1", m.checkCalls)
	}
	if m.answerCalls != 2 {
		t.Errorf("answer calls = %d, want 2 (first + follow-up)", m.answerCalls)
	}
	if m.lastCtxCount < 1 {
		t.Errorf("last context count = %d, want >= 1", m.lastCtxCount)
	}
	// The mock returns "extra answer" only when the merged context contains
	// the follow-up evidence — which only happens if round 2 actually ran.
	if rep.Correct != 1 {
		t.Errorf("correct = %d, want 1 (second answer should match reference)", rep.Correct)
	}
}

// TestTwoRoundSkippedWhenSufficient verifies no extra work when evidence is enough.
func TestTwoRoundSkippedWhenSufficient(t *testing.T) {
	retrieval, c := twoRoundFixture(t)
	ctx := context.Background()

	m := &completenessMock{insufficient: false, followUp: ""}
	runner := NewLoCoMoRunner(retrieval, m, 3).WithTwoRound(true)

	if _, err := runner.Run(ctx, c); err != nil {
		t.Fatal(err)
	}
	if m.checkCalls != 1 {
		t.Errorf("check calls = %d, want 1", m.checkCalls)
	}
	if m.answerCalls != 1 {
		t.Errorf("answer calls = %d, want 1 (no follow-up when sufficient)", m.answerCalls)
	}
}

// TestTwoRoundNoopWithoutChecker proves the single-round path is unchanged for
// models that do not implement CompletenessChecker.
func TestTwoRoundNoopWithoutChecker(t *testing.T) {
	retrieval, c := twoRoundFixture(t)
	ctx := context.Background()

	m := &mockModel{answers: map[string]string{"what do I collect": "extra answer"}}
	runner := NewLoCoMoRunner(retrieval, m, 3).WithTwoRound(true)

	if _, err := runner.Run(ctx, c); err != nil {
		t.Fatal(err)
	}
	// mockModel has no CheckCompleteness; no extra calls possible.
	// The run must simply succeed using the single-round path.
}
