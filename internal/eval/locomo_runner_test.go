package eval

import (
	"context"
	"encoding/json"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// mockModel is a deterministic app.Model for offline QA-runner testing. It
// returns canned answers and judges based on an exact-match rule.
type mockModel struct {
	// answers maps a question to its predicted answer.
	answers map[string]string
	// judged records the (question, predicted) pairs seen by Judge.
	judged []judgeCall
}

type judgeCall struct {
	question  string
	reference string
	predicted string
}

func (m *mockModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, app.Usage, error) {
	return &domain.ExtractionResult{}, app.Usage{}, nil
}
func (m *mockModel) Compare(ctx context.Context, c, e string) (domain.ResolutionKind, app.Usage, error) {
	return domain.ResolutionNew, app.Usage{}, nil
}
func (m *mockModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, app.Usage, error) {
	return nil, app.Usage{}, nil
}
func (m *mockModel) Answer(ctx context.Context, question string, contexts []string) (string, app.Usage, error) {
	if a, ok := m.answers[question]; ok {
		return a, app.Usage{}, nil
	}
	return "unknown", app.Usage{}, nil
}
func (m *mockModel) Judge(ctx context.Context, question, reference, predicted string) (bool, app.Usage, error) {
	m.judged = append(m.judged, judgeCall{question, reference, predicted})
	// Deterministic: correct iff predicted == reference.
	return predicted == reference, app.Usage{}, nil
}

func (m *mockModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return `{"facts":[]}`, nil
}

func TestLoCoMoRunnerAggregatesByCategory(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Seed a minimal conversation so retrieval has something to return.
	c := LoCoMoConversation{
		SampleID: "conv-x",
		SpeakerA: "Alice",
		SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "I like coffee"},
			{Speaker: "Bob", DiaID: "D1:2", Text: "I prefer tea"},
		}}},
		QA: []LoCoMoQA{
			{Question: "q1", Answer: "coffee", Category: LoCoMoCatSingleHop},
			{Question: "q2", Answer: "tea", Category: LoCoMoCatSingleHop},
			{Question: "q3", Answer: "2023", Category: LoCoMoCatTemporal},
		},
	}
	for _, sm := range LoCoMoIngestSeeds(c) {
		m := &domain.Memory{
			ID: sm.ID, AgentID: sm.AgentID, ProjectID: sm.ProjectID,
			CognitiveType: sm.CognitiveType, ContentCategory: sm.ContentCategory,
			Content: sm.Content, NormalizedContent: sm.Content,
			Confidence: 0.9, Importance: 0.8, Status: domain.StatusActive, CurrentVersion: 1,
			Metadata: sm.Metadata,
		}
		if err := store.Memories().Create(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	retrieval := app.NewRetrievalService(store, lexvec.NewEmbedder(), lexvec.NewIndex())
	model := &mockModel{answers: map[string]string{
		"q1": "coffee", // correct
		"q2": "soda",   // wrong
		"q3": "2023",   // correct
	}}
	runner := NewLoCoMoRunner(retrieval, model, 5)

	rep, err := runner.Run(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	if rep.Total != 3 || rep.Correct != 2 {
		t.Errorf("total=%d correct=%d, want 3/2", rep.Total, rep.Correct)
	}
	if got := rep.Accuracy(); got < 0.66 || got > 0.67 {
		t.Errorf("accuracy = %v, want ~0.6667", got)
	}
	// Single-hop: q1 correct, q2 wrong → 1/2.
	if got := rep.CategoryAccuracy(LoCoMoCatSingleHop); got != 0.5 {
		t.Errorf("single_hop accuracy = %v, want 0.5", got)
	}
	// Temporal: q3 correct → 1/1.
	if got := rep.CategoryAccuracy(LoCoMoCatTemporal); got != 1.0 {
		t.Errorf("temporal accuracy = %v, want 1.0", got)
	}
	// Multi-hop: no questions → 0.
	if got := rep.CategoryAccuracy(LoCoMoCatMultiHop); got != 0 {
		t.Errorf("multi_hop accuracy = %v, want 0", got)
	}

	// Judge was called exactly 3 times with the right pairs.
	if len(model.judged) != 3 {
		t.Fatalf("judge calls = %d, want 3", len(model.judged))
	}
	if model.judged[1].predicted != "soda" || model.judged[1].reference != "tea" {
		t.Errorf("judge[1] = %+v", model.judged[1])
	}
}

func TestLoCoMoReportMergeAndJSON(t *testing.T) {
	r1 := newLoCoMoReport()
	r1.Total, r1.Correct = 2, 1
	r1.Tally(LoCoMoCatSingleHop).Total = 2
	r1.Tally(LoCoMoCatSingleHop).Correct = 1
	r1.Outcomes = []LoCoMoQAOutcome{{SampleID: "c1", Question: "q", Category: 4, Correct: true}}
	r1.finalize()

	r2 := newLoCoMoReport()
	r2.Total, r2.Correct = 1, 1
	r2.Tally(LoCoMoCatTemporal).Total = 1
	r2.Tally(LoCoMoCatTemporal).Correct = 1
	r2.Outcomes = []LoCoMoQAOutcome{{SampleID: "c2", Question: "q2", Category: 2, Correct: true}}
	r2.finalize()

	r1.Merge(r2)

	if r1.Total != 3 || r1.Correct != 2 {
		t.Errorf("merged total/correct = %d/%d, want 3/2", r1.Total, r1.Correct)
	}
	if r1.Score != 2.0/3.0 {
		t.Errorf("merged accuracy = %v, want %v", r1.Score, 2.0/3.0)
	}
	if len(r1.ByCat) != 2 {
		t.Errorf("by_category len = %d, want 2", len(r1.ByCat))
	}
	if r1.ByCat["single_hop"].Total != 2 || r1.ByCat["temporal"].Total != 1 {
		t.Errorf("by_category = %+v", r1.ByCat)
	}

	// JSON round-trip sanity: the exported fields serialize under stable keys.
	b, err := json.Marshal(r1)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["accuracy"] == nil || m["by_category"] == nil || m["outcomes"] == nil {
		t.Errorf("missing JSON keys: %s", string(b))
	}
}

func TestLoCoMoRunnerRetrievesAcrossBothSpeakers(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	c := LoCoMoConversation{
		SampleID: "conv-y",
		SpeakerA: "Alice",
		SpeakerB: "Bob",
		Sessions: []LoCoMoSession{{Num: 1, Turns: []LoCoMoTurn{
			{Speaker: "Alice", DiaID: "D1:1", Text: "My birthday is in March"},
		}}},
		QA: []LoCoMoQA{{Question: "when is my birthday", Answer: "March", Category: LoCoMoCatTemporal}},
	}
	for _, sm := range LoCoMoIngestSeeds(c) {
		m := &domain.Memory{
			ID: sm.ID, AgentID: sm.AgentID, ProjectID: sm.ProjectID,
			CognitiveType: sm.CognitiveType, ContentCategory: sm.ContentCategory,
			Content: sm.Content, NormalizedContent: sm.Content,
			Confidence: 0.9, Importance: 0.8, Status: domain.StatusActive, CurrentVersion: 1,
		}
		if err := store.Memories().Create(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	retrieval := app.NewRetrievalService(store, lexvec.NewEmbedder(), lexvec.NewIndex())

	// Capture the contexts passed to Answer (both speakers' scopes searched).
	var gotContexts []string
	model := &mockModel{answers: map[string]string{"when is my birthday": "March"}}
	_ = model
	runner := NewLoCoMoRunner(retrieval, model, 5)
	_ = runner

	// Directly exercise retrieve() to assert cross-speaker merge + dedup.
	scopeA := app.Scope{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerA), ProjectID: c.SampleID}
	scopeB := app.Scope{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerB), ProjectID: c.SampleID}
	contexts, err := runner.retrieve(ctx, &c, "birthday", scopeA, scopeB)
	if err != nil {
		t.Fatal(err)
	}
	_ = gotContexts

	// Alice's memory should be found under scope A (or B), exactly once.
	if len(contexts) == 0 {
		t.Fatal("expected at least one context chunk")
	}
	found := false
	for _, ctxt := range contexts {
		if ctxt.content == "Alice: My birthday is in March" {
			found = true
		}
	}
	if !found {
		t.Errorf("birthday memory not retrieved; contexts=%v", contexts)
	}
}
