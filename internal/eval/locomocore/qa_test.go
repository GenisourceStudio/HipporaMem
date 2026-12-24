package locomocore

import (
	"context"
	"fmt"
	"strings"
	"testing"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	eval "hippora/internal/eval"
)

type fakeQA struct {
	answer       string
	judge        bool
	calls        int
	lastContexts []string
	judgeCalls   int
}

func (f *fakeQA) Answer(_ context.Context, _ string, contexts []string) (string, error) {
	f.calls++
	f.lastContexts = append([]string(nil), contexts...)
	return f.answer, nil
}
func (f *fakeQA) Judge(_ context.Context, _, _, _ string) (bool, error) {
	f.judgeCalls++
	return f.judge, nil
}

func TestEvaluateQAReadsFromCoreContextAndCountsCorrect(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	fake := &fakeQA{answer: "8 May 2023", judge: true}
	report, err := EvaluateQA(ctx, svc, fake, conv, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 2 || report.Correct != 2 || report.Accuracy != 1 {
		t.Fatalf("report = %+v, want 2/2 correct", report)
	}
	if fake.calls != 2 || fake.judgeCalls != 2 {
		t.Fatalf("calls answer=%d judge=%d, want 2 each", fake.calls, fake.judgeCalls)
	}
	if len(fake.lastContexts) == 0 || !strings.Contains(strings.Join(fake.lastContexts, " "), "sunrise") {
		t.Fatalf("answer model did not receive retrieved context: %v", fake.lastContexts)
	}
	if report.ByCategory["single_hop"].Correct != 1 || report.ByCategory["temporal"].Correct != 1 {
		t.Fatalf("by category = %+v", report.ByCategory)
	}
}

func TestEvaluateQASkipsAdversarialAndEmptyReference(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()
	conv.QA = append(conv.QA,
		eval.LoCoMoQA{Question: "adv?", Answer: "x", Evidence: []string{"D1:1"}, Category: eval.LoCoMoCatAdversarial},
		eval.LoCoMoQA{Question: "no reference", Answer: "", Category: eval.LoCoMoCatSingleHop},
	)
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	fake := &fakeQA{answer: "x", judge: false}
	report, err := EvaluateQA(ctx, svc, fake, conv, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 2 {
		t.Fatalf("total = %d, want 2 (adversarial and empty reference skipped)", report.Total)
	}
	if report.Correct != 0 || report.Accuracy != 0 {
		t.Fatalf("accuracy = %+v, want 0", report)
	}
	if _, ok := report.ByCategory["adversarial"]; ok {
		t.Fatal("adversarial category must not appear")
	}
}

func TestEvaluateQARequiresModelAndRetrieval(t *testing.T) {
	if _, err := EvaluateQA(context.Background(), nil, &fakeQA{}, fixtureConversation(), 10); err == nil {
		t.Fatal("nil retrieval must fail")
	}
	memories, store := newTestService(t)
	_ = memories
	svc := coreapp.NewRetrievalService(store)
	if _, err := EvaluateQA(context.Background(), svc, nil, fixtureConversation(), 10); err == nil {
		t.Fatal("nil QA model must fail")
	}
}

func TestLLMQAParsesJudgeJSONAndFences(t *testing.T) {
	q := LLMQA{Complete: func(_ context.Context, system, prompt string, _ int) (string, error) {
		if strings.Contains(system, "judge whether") {
			return "```json\n{\"correct\":true}\n```", nil
		}
		return "  the answer is 8 May 2023  ", nil
	}}
	got, err := q.Answer(context.Background(), "when?", []string{"a"})
	if err != nil || got != "the answer is 8 May 2023" {
		t.Fatalf("answer = %q err=%v", got, err)
	}
	ok, err := q.Judge(context.Background(), "q", "ref", "pred")
	if err != nil || !ok {
		t.Fatalf("judge = %v err=%v, want true", ok, err)
	}
}

type captureQA struct {
	question string
	contexts []string
}

func (c *captureQA) Answer(_ context.Context, question string, contexts []string) (string, error) {
	c.question = question
	c.contexts = append([]string(nil), contexts...)
	return "x", nil
}
func (c *captureQA) Judge(_ context.Context, _, _, _ string) (bool, error) { return true, nil }

func TestEvaluateQAAnchorsSessionDatesForTemporalQuestions(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation() // session DateTime = "1:00 pm on 8 May 2023"
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	capture := &captureQA{}
	if _, err := EvaluateQA(ctx, svc, capture, conv, 10); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(capture.question, "Conversation timeline:") {
		t.Fatalf("question missing conversation timeline anchor: %q", capture.question)
	}
	joined := strings.Join(capture.contexts, " | ")
	if !strings.Contains(joined, "8 May 2023") {
		t.Fatalf("contexts missing session date anchor: %q", joined)
	}
}

func TestEvaluateQAWithOptionsMultiQueryStillReturnsReport(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	fake := &fakeQA{answer: "x", judge: true}
	report, err := EvaluateQAWithOptions(ctx, svc, fake, conv, ContextOptions{TopK: 10, MultiQuery: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 2 || report.Correct != 2 {
		t.Fatalf("report = %+v", report)
	}
}

type countingSearch struct {
	calls int
	limit int
}

func (c *countingSearch) Search(_ context.Context, in coreapp.RetrievalInput) (coreapp.RetrievalResult, error) {
	c.calls++
	return coreapp.RetrievalResult{Items: nil}, nil
}

func TestMergeRetrievalItemsIssuesVariantQueries(t *testing.T) {
	c := &countingSearch{}
	items := mergeRetrievalItems(context.Background(), c, Scope("conv-x"), []string{"what does John collect", "collect", "what does John collect"}, 10)
	_ = items
	if c.calls < 2 {
		t.Fatalf("variant queries were not issued: calls=%d", c.calls)
	}
}

type fullSearch struct{ calls int }

func (f *fullSearch) Search(_ context.Context, in coreapp.RetrievalInput) (coreapp.RetrievalResult, error) {
	f.calls++
	items := make([]coreapp.RetrievalItem, 0, in.TopK)
	for i := 0; i < in.TopK; i++ {
		items = append(items, coreapp.RetrievalItem{Memory: domain.Memory{ID: domain.MemoryID(fmt.Sprintf("q%d-%d", f.calls, i))}})
	}
	return coreapp.RetrievalResult{Items: items}, nil
}

func TestMergeRetrievalItemsAllowsVariantsAfterFullPrimary(t *testing.T) {
	f := &fullSearch{}
	items := mergeRetrievalItems(context.Background(), f, Scope("conv-x"), []string{"what does John collect", "collect"}, 10)
	if f.calls < 2 {
		t.Fatalf("variant query not issued after primary filled topK: calls=%d items=%d", f.calls, len(items))
	}
	for _, it := range items {
		if len(string(it.Memory.ID)) > 0 && string(it.Memory.ID)[:2] == "q2" {
			return
		}
	}
	t.Fatalf("no variant item in merged pool: %v", items)
}
