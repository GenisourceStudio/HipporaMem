package app

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
)

// fakeModel returns fixed extraction results without calling a real gateway.
type fakeModel struct {
	result      *domain.ExtractionResult
	err         error
	compareKind domain.ResolutionKind
	started     chan struct{}
	wait        <-chan struct{}
	startOnce   sync.Once
}

func (f *fakeModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, Usage, error) {
	if f.started != nil {
		f.startOnce.Do(func() { close(f.started) })
	}
	if f.wait != nil {
		select {
		case <-f.wait:
		case <-ctx.Done():
			return nil, Usage{}, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, Usage{}, f.err
	}
	if f.result == nil {
		f.result = &domain.ExtractionResult{}
	}
	return f.result, Usage{Model: "fake", InputTokens: 10, OutputTokens: 5}, nil
}

func (f *fakeModel) Compare(ctx context.Context, candidate, existing string) (domain.ResolutionKind, Usage, error) {
	if f.compareKind == "" {
		return domain.ResolutionUnrelated, Usage{}, nil
	}
	return f.compareKind, Usage{}, nil
}

func (f *fakeModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, Usage, error) {
	return nil, Usage{}, nil
}

func (f *fakeModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return "", nil
}

func (f *fakeModel) Answer(ctx context.Context, question string, contexts []string) (string, Usage, error) {
	return "", Usage{}, nil
}

func (f *fakeModel) Judge(ctx context.Context, question, reference, predicted string) (bool, Usage, error) {
	return false, Usage{}, nil
}

func openTestStore(t *testing.T) *sqlite.Store {
	t.Helper()
	ctx := context.Background()
	s, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestIngestEnqueuesJob(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &fakeModel{result: &domain.ExtractionResult{
		Candidates: []domain.Candidate{
			{
				Content:         "The project uses SQLite for its initial local edition.",
				CognitiveType:   "semantic",
				ContentCategory: "project_fact",
				Confidence:      0.96,
				Importance:      0.88,
				Evidence:        domain.Evidence{SourceRef: "session/123", Span: "uses SQLite"},
			},
		},
	}}

	svc := NewIngestService(store, model, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope:     Scope{AgentID: "agent-1", ProjectID: "project-1"},
		Source:    SourceInput{SourceType: "conversation", SourceRef: "session/123"},
		Content:   ContentInput{Text: "The project uses SQLite for its initial local edition."},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	// Ingest is now async: it returns pending and enqueues a job.
	if res.ProcessingStatus != "pending" {
		t.Fatalf("processing status = %q, want pending", res.ProcessingStatus)
	}

	// The event should be persisted and a formation job enqueued.
	evt, err := store.Events().Get(ctx, domain.ID(res.EventID))
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if evt.AgentID != "agent-1" || evt.ProjectID != "project-1" {
		t.Errorf("event scope not persisted: %+v", evt)
	}

	// A formation job should exist and be claimable.
	job, err := store.Jobs().Claim(ctx, "test-worker", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("claim job: %v", err)
	}
	if job.JobType != JobTypeFormation {
		t.Errorf("job type = %q, want formation", job.JobType)
	}
}

func TestWorkerProcessesFormation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &fakeModel{result: &domain.ExtractionResult{
		Candidates: []domain.Candidate{
			{
				Content:         "The project uses SQLite for its initial local edition.",
				CognitiveType:   "semantic",
				ContentCategory: "project_fact",
				Confidence:      0.96,
				Importance:      0.88,
				Evidence:        domain.Evidence{SourceRef: "session/123", Span: "uses SQLite"},
			},
		},
	}}

	svc := NewIngestService(store, model, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope:     Scope{AgentID: "agent-1", ProjectID: "project-1"},
		Source:    SourceInput{SourceType: "conversation", SourceRef: "session/123"},
		Content:   ContentInput{Text: "The project uses SQLite for its initial local edition."},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}

	// Run the worker once (single step) to process the enqueued job.
	worker := NewWorker(store, svc, nil, WorkerOptions{PollInterval: time.Second, LeaseTTL: time.Minute})
	if !worker.step(ctx) {
		t.Fatal("expected worker to process a job")
	}

	// The event should now be processed.
	evt, _ := store.Events().Get(ctx, domain.ID(res.EventID))
	if evt.ProcessingStatus != "processed" {
		t.Errorf("event status = %q, want processed", evt.ProcessingStatus)
	}

	// A memory should have been persisted (search by keyword).
	found, err := store.Memories().Search(ctx, "SQLite", domain.SearchFilter{AgentID: "agent-1", ProjectID: "project-1"}, 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(found) == 0 {
		t.Error("expected a memory to be persisted after formation")
	}
}


func TestWorkerPreservesAgentPrivateMemoryScope(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &fakeModel{result: &domain.ExtractionResult{
		Candidates: []domain.Candidate{
			{
				Content:         "Agent A keeps this private note.",
				CognitiveType:   "semantic",
				ContentCategory: "note",
				Confidence:      0.9,
				Importance:      0.7,
				Evidence:        domain.Evidence{SourceRef: "session/private-1", Span: "private note"},
			},
		},
	}}

	svc := NewIngestService(store, model, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{
			Type:    domain.ScopeAgentPrivate,
			AgentID: "agent-a",
		},
		Source:  SourceInput{SourceType: "conversation", SourceRef: "session/private-1"},
		Content: ContentInput{Text: "Agent A keeps this private note."},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}

	worker := NewWorker(store, svc, nil, WorkerOptions{PollInterval: time.Second, LeaseTTL: time.Minute})
	if !worker.step(ctx) {
		t.Fatal("expected worker to process a job")
	}

	found, err := store.Memories().ListActive(ctx, domain.SearchFilter{
		AgentID:   "agent-a",
		ScopeTypes: []domain.ScopeType{domain.ScopeAgentPrivate},
	}, 10)
	if err != nil {
		t.Fatalf("list agent-private memories: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("agent-private memory count = %d, want 1", len(found))
	}
	if found[0].Memory.ScopeType != domain.ScopeAgentPrivate {
		t.Fatalf("memory scope type = %q, want %q", found[0].Memory.ScopeType, domain.ScopeAgentPrivate)
	}
	if found[0].Memory.AgentID != "agent-a" {
		t.Fatalf("memory agent id = %q, want agent-a", found[0].Memory.AgentID)
	}
	_ = res
}

func TestIngestFiltersLowValue(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// A model that would fail if called — proving the rules filter runs first.
	model := &fakeModel{err: errShouldNotCall}

	svc := NewIngestService(store, model, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType:      "conversation.completed",
		Content:        ContentInput{Text: "ok"},
		IdempotencyKey: "filtered-key",
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.ProcessingStatus != "filtered" {
		t.Fatalf("processing status = %q, want filtered", res.ProcessingStatus)
	}
	retry, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Content: ContentInput{Text: "ok"},
		IdempotencyKey: "filtered-key",
	})
	if err != nil { t.Fatalf("retry filtered ingest: %v", err) }
	if retry.EventID != res.EventID { t.Fatalf("filtered retry event ID = %s, want %s", retry.EventID, res.EventID) }
}

func TestIngestIdempotent(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &fakeModel{result: &domain.ExtractionResult{}}
	svc := NewIngestService(store, model, UUID, nil, nil)

	in := IngestInput{
		EventType:      "conversation.completed",
		Scope:          Scope{AgentID: "a"},
		Source:         SourceInput{SourceType: "conversation", SourceRef: "s/1"},
		Content:        ContentInput{Text: "A durable fact worth remembering."},
		IdempotencyKey: "idem-1",
	}

	first, err := svc.Ingest(ctx, in)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	second, err := svc.Ingest(ctx, in)
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if first.EventID != second.EventID {
		t.Errorf("idempotency violated: first=%s second=%s", first.EventID, second.EventID)
	}
}

func TestIngestIdempotencyIsScopedAndPayloadBound(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	svc := NewIngestService(store, &fakeModel{result: &domain.ExtractionResult{}}, UUID, nil, nil)
	base := IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{AgentID: "agent-a", ProjectID: "project-a"},
		Content: ContentInput{Text: "A durable fact worth remembering."},
		IdempotencyKey: "shared-key",
	}
	first, err := svc.Ingest(ctx, base)
	if err != nil { t.Fatalf("first ingest: %v", err) }
	otherScope := base
	otherScope.Scope.ProjectID = "project-b"
	second, err := svc.Ingest(ctx, otherScope)
	if err != nil { t.Fatalf("ingest in another scope: %v", err) }
	if first.EventID == second.EventID { t.Fatal("same key in different projects must create distinct events") }
	reused := base
	reused.Content.Text = "A different payload."
	if _, err := svc.Ingest(ctx, reused); err == nil { t.Fatal("expected different-payload reuse to fail") }
}

func TestIngestConcurrentDuplicateCreatesOneEventAndJob(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	svc := NewIngestService(store, &fakeModel{result: &domain.ExtractionResult{}}, UUID, nil, nil)
	in := IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{AgentID: "agent-concurrent", ProjectID: "project-concurrent"},
		Source: SourceInput{SourceType: "conversation", SourceRef: "session/concurrent"},
		Content: ContentInput{Text: "Concurrent requests must create one event and one job."},
		IdempotencyKey: "concurrent-key",
	}
	const callers = 12
	results := make(chan *IngestResult, callers)
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := svc.Ingest(ctx, in)
			if err != nil { errs <- err; return }
			results <- result
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs { t.Errorf("concurrent ingest: %v", err) }
	var eventID string
	for result := range results {
		if eventID == "" { eventID = result.EventID }
		if result.EventID != eventID { t.Errorf("different event IDs: %s vs %s", eventID, result.EventID) }
	}
	if eventID == "" { t.Fatal("no successful ingest result") }
	var events, jobs int
	if err := store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE idempotency_key = ?", in.IdempotencyKey).Scan(&events); err != nil { t.Fatal(err) }
	if err := store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE job_type = ?", JobTypeFormation).Scan(&jobs); err != nil { t.Fatal(err) }
	if events != 1 { t.Errorf("event count = %d, want 1", events) }
	if jobs != 1 { t.Errorf("formation job count = %d, want 1", jobs) }
}

func TestValidateCandidate(t *testing.T) {
	good := &domain.Candidate{
		Content:         "x",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.5,
		Importance:      0.5,
	}
	if err := validateCandidate(good); err != nil {
		t.Errorf("valid candidate rejected: %v", err)
	}

	cases := []struct {
		name string
		mut  func(*domain.Candidate)
	}{
		{"empty content", func(c *domain.Candidate) { c.Content = "  " }},
		{"missing cognitive type", func(c *domain.Candidate) { c.CognitiveType = "" }},
		{"missing category", func(c *domain.Candidate) { c.ContentCategory = "" }},
		{"confidence out of range", func(c *domain.Candidate) { c.Confidence = 1.5 }},
		{"importance out of range", func(c *domain.Candidate) { c.Importance = -0.1 }},
	}
	for _, tc := range cases {
		c := *good
		tc.mut(&c)
		if err := validateCandidate(&c); err == nil {
			t.Errorf("%s: expected validation error, got nil", tc.name)
		}
	}
}

var errShouldNotCall = &modelErr{}

type modelErr struct{}

func (e *modelErr) Error() string { return "model should not be called" }
