package locomocore

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	eval "hippora/internal/eval"
)

func newTestService(t *testing.T) (*coreapp.MemoryService, *sqlitecore.Store) {
	t.Helper()
	store, err := sqlitecore.Open(context.Background(), filepath.Join(t.TempDir(), "locomo-core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return coreapp.NewMemoryService(store, nil), store
}

func fixtureConversation() eval.LoCoMoConversation {
	return eval.LoCoMoConversation{
		SampleID: "conv-test",
		SpeakerA: "Alice",
		SpeakerB: "Bob",
		Sessions: []eval.LoCoMoSession{{
			Num: 1, DateTime: "1:00 pm on 8 May 2023",
			Turns: []eval.LoCoMoTurn{
				{Speaker: "Alice", DiaID: "D1:1", Text: "I went to the LGBTQ support group today."},
				{Speaker: "Bob", DiaID: "D1:2", Text: "That sounds lovely."},
				{Speaker: "Alice", DiaID: "D1:3", Text: "I painted a sunrise last weekend."},
			},
		}},
		QA: []eval.LoCoMoQA{
			{Question: "When did Alice go to the LGBTQ support group?", Answer: "8 May 2023", Evidence: []string{"D1:1"}, Category: eval.LoCoMoCatTemporal},
			{Question: "What did Alice paint last weekend?", Answer: "a sunrise", Evidence: []string{"D1:3"}, Category: eval.LoCoMoCatSingleHop},
		},
	}
}

func TestSeedCreatesLocomoMemoriesInOneScopeAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()

	created, err := Seed(ctx, memories, conv)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if created != 3 {
		t.Fatalf("created = %d, want 3", created)
	}
	again, err := Seed(ctx, memories, conv)
	if err != nil {
		t.Fatalf("re-seed: %v", err)
	}
	if again != 0 {
		t.Fatalf("re-seed created %d, want 0 (idempotent)", again)
	}
	// Retrieval must see all three turns, and only for this conversation's scope.
	svc := coreapp.NewRetrievalService(store)
	out, err := svc.Search(ctx, coreapp.RetrievalInput{Query: "LGBTQ support group", VisibleScopes: []domain.Scope{Scope("conv-test")}, TopK: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) == 0 {
		t.Fatal("no retrieval hits for seeded LoCoMo turn")
	}
	for _, item := range out.Items {
		if item.Memory.Scope != Scope("conv-test") {
			t.Fatalf("leaked item scope %+v", item.Memory.Scope)
		}
	}
}

func TestEvaluateMeasuresEvidenceRecallAtK(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	report, err := Evaluate(ctx, svc, conv, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 2 {
		t.Fatalf("total questions = %d, want 2", report.Total)
	}
	if report.Overall.EvidenceTotal != 2 || report.Overall.EvidenceHit != 2 {
		t.Fatalf("evidence hit = %+v, want 2/2", report.Overall)
	}
	if report.Overall.Recall != 1 || report.Overall.CompleteRate != 1 {
		t.Fatalf("overall recall = %+v, want 1.0", report.Overall)
	}
	if len(report.ByCategory) != 2 {
		t.Fatalf("by category = %+v", report.ByCategory)
	}
	for _, q := range report.Questions {
		if len(q.Rank) != 1 || q.Rank[0] == 0 {
			t.Fatalf("question rank = %+v, want evidence in topK", q)
		}
	}
}

func TestEvaluateSkipsAdversarialAndMissingEvidence(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()
	conv.QA = append(conv.QA,
		eval.LoCoMoQA{Question: "adversarial?", Evidence: []string{"D1:1"}, Category: eval.LoCoMoCatAdversarial},
		eval.LoCoMoQA{Question: "no evidence", Category: eval.LoCoMoCatSingleHop},
	)
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	report, err := Evaluate(ctx, svc, conv, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 2 {
		t.Fatalf("total = %d, want 2 (adversarial/no-evidence skipped)", report.Total)
	}
	if _, ok := report.ByCategory["adversarial"]; ok {
		t.Fatal("adversarial must not be in report")
	}
}

func TestEvaluateCountsPartialEvidenceAsNotComplete(t *testing.T) {
	ctx := context.Background()
	memories, store := newTestService(t)
	conv := fixtureConversation()
	conv.QA = []eval.LoCoMoQA{{Question: "LGBTQ support group sunrise", Evidence: []string{"D1:1", "D1:99"}, Category: eval.LoCoMoCatMultiHop}}
	if _, err := Seed(ctx, memories, conv); err != nil {
		t.Fatal(err)
	}
	svc := coreapp.NewRetrievalService(store)
	report, err := Evaluate(ctx, svc, conv, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Overall.EvidenceTotal != 2 || report.Overall.EvidenceHit != 1 {
		t.Fatalf("hit = %+v, want 1/2", report.Overall)
	}
	if report.Overall.Complete != 0 || report.Overall.CompleteRate != 0 {
		t.Fatalf("complete = %+v, want 0", report.Overall)
	}
	if report.Overall.Recall != 0.5 {
		t.Fatalf("recall = %v, want 0.5", report.Overall.Recall)
	}
}
