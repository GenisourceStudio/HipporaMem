package eval

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// countingModel records how many Answer/Judge calls happen concurrently.
type countingModel struct {
	mu        sync.Mutex
	inFlight  int
	maxFlight int
	answers   map[string]string
	// delay simulates LLM latency so overlapping calls are observable.
	delay time.Duration
}

func (m *countingModel) Extract(context.Context, string) (*domain.ExtractionResult, app.Usage, error) {
	return &domain.ExtractionResult{}, app.Usage{}, nil
}
func (m *countingModel) Compare(context.Context, string, string) (domain.ResolutionKind, app.Usage, error) {
	return domain.ResolutionNew, app.Usage{}, nil
}
func (m *countingModel) ExtractEntities(context.Context, string) ([]domain.Entity, app.Usage, error) {
	return nil, app.Usage{}, nil
}
func (m *countingModel) Answer(_ context.Context, question string, _ []string) (string, app.Usage, error) {
	m.enter()
	defer m.leave()
	time.Sleep(m.delay)
	// The runner appends "\n(Conversation timeline: ...)" to the question, so
	// strip that suffix before the exact lookup (a prefix match would confuse
	// "question 1" with "question 11").
	base := question
	if i := strings.Index(base, "\n(Conversation timeline:"); i >= 0 {
		base = base[:i]
	}
	if a, ok := m.answers[base]; ok {
		return a, app.Usage{}, nil
	}
	return "unknown", app.Usage{}, nil
}
func (m *countingModel) Judge(_ context.Context, _ string, reference, predicted string) (bool, app.Usage, error) {
	m.enter()
	defer m.leave()
	time.Sleep(m.delay)
	return predicted == reference, app.Usage{}, nil
}

func (m *countingModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return `{"facts":[]}`, nil
}

func (m *countingModel) enter() {
	m.mu.Lock()
	m.inFlight++
	if m.inFlight > m.maxFlight {
		m.maxFlight = m.inFlight
	}
	m.mu.Unlock()
}
func (m *countingModel) leave() {
	m.mu.Lock()
	m.inFlight--
	m.mu.Unlock()
}

func buildConcurrencyFixture(t *testing.T, n int) (*app.RetrievalService, LoCoMoConversation) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir()+"/cc.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	c := LoCoMoConversation{SampleID: "conv-cc", SpeakerA: "Alice", SpeakerB: "Bob"}
	c.Sessions = []LoCoMoSession{{Num: 1, DateTime: "1 January 2023"}}
	for i := 0; i < n; i++ {
		c.Sessions[0].Turns = append(c.Sessions[0].Turns, LoCoMoTurn{
			Speaker: "Alice",
			DiaID:   fmt.Sprintf("D1:%d", i+1),
			Text:    fmt.Sprintf("fact number %d about topic %d", i, i),
		})
		c.QA = append(c.QA, LoCoMoQA{
			Question: fmt.Sprintf("question %d", i),
			Answer:   fmt.Sprintf("answer %d", i),
			Category: LoCoMoCatSingleHop,
		})
	}

	emb := lexvec.NewEmbedder()
	idx := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, emb, idx)
	seed := NewRunner(store, retrieval, app.NewVectorIndexer(emb, idx))
	if err := seed.Seed(ctx, LoCoMoIngestSeeds(c)); err != nil {
		t.Fatal(err)
	}
	return retrieval, c
}

// TestConcurrentMatchesSequential verifies that running with concurrency > 1
// produces exactly the same report as the sequential path.
func TestConcurrentMatchesSequential(t *testing.T) {
	retrieval, c := buildConcurrencyFixture(t, 12)

	answers := map[string]string{}
	for i := 0; i < 12; i++ {
		answers[fmt.Sprintf("question %d", i)] = fmt.Sprintf("answer %d", i)
	}

	mk := func(conc int) LoCoMoReport {
		m := &countingModel{answers: answers, delay: time.Millisecond}
		rep, err := NewLoCoMoRunner(retrieval, m, 3).WithConcurrency(conc).Run(context.Background(), c)
		if err != nil {
			t.Fatalf("concurrency=%d: %v", conc, err)
		}
		return rep
	}

	seq := mk(1)
	par := mk(4)

	if seq.Total != par.Total || seq.Correct != par.Correct {
		t.Errorf("totals differ: seq=%d/%d par=%d/%d", seq.Correct, seq.Total, par.Correct, par.Total)
	}
	if len(seq.Outcomes) != len(par.Outcomes) {
		t.Fatalf("outcome count differs: %d vs %d", len(seq.Outcomes), len(par.Outcomes))
	}
	// Both should be perfect here: each answer equals its reference.
	if par.Correct != par.Total {
		t.Errorf("parallel run correct=%d, want all %d", par.Correct, par.Total)
	}
	if seq.Correct != seq.Total {
		t.Errorf("sequential run correct=%d, want all %d", seq.Correct, seq.Total)
	}
	// Outcomes must stay aligned with question order.
	for i := range seq.Outcomes {
		if seq.Outcomes[i].Question != par.Outcomes[i].Question {
			t.Errorf("outcome %d out of order: %q vs %q", i, seq.Outcomes[i].Question, par.Outcomes[i].Question)
		}
	}
}

// TestConcurrencyActuallyParallel proves the worker pool overlaps LLM calls.
func TestConcurrencyActuallyParallel(t *testing.T) {
	retrieval, c := buildConcurrencyFixture(t, 8)
	m := &countingModel{answers: map[string]string{}, delay: 10 * time.Millisecond}

	if _, err := NewLoCoMoRunner(retrieval, m, 3).WithConcurrency(4).Run(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if m.maxFlight < 2 {
		t.Errorf("max concurrent LLM calls = %d, want >= 2 (worker pool not parallel)", m.maxFlight)
	}
	t.Logf("max concurrent calls observed: %d", m.maxFlight)
}
