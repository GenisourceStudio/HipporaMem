package app

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
)

func TestWorkerRetryOnFailure(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// A model that always fails, to exercise the retry path.
	model := &fakeModel{err: errShouldNotCall}

	svc := NewIngestService(store, model, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope:     Scope{AgentID: "a", ProjectID: "p"},
		Content:   ContentInput{Text: "Something worth remembering."},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	_ = res

	worker := NewWorker(store, svc, nil, WorkerOptions{PollInterval: time.Second, LeaseTTL: time.Minute})
	// First step: job fails and goes to retrying (attempt 1 < max 3).
	if !worker.step(ctx) {
		t.Fatal("expected worker to claim a job")
	}

	// The job should now be in retrying state, not pending.
	job, err := store.Jobs().Claim(ctx, "w2", time.Now().Add(time.Minute))
	if err == nil {
		// A retrying job whose available_at is in the future should NOT be
		// claimable yet.
		t.Errorf("retrying job with future available_at should not be claimable; got job %v", job.ID)
	}
}

func TestWorkerLeaseRecovery(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	model := &fakeModel{result: &domain.ExtractionResult{}}
	svc := NewIngestService(store, model, UUID, nil, nil)
	_, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope:     Scope{AgentID: "a", ProjectID: "p"},
		Content:   ContentInput{Text: "A durable fact."},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}

	// Worker A claims with a short lease (already expired).
	job, err := store.Jobs().Claim(ctx, "worker-A", time.Now().Add(-time.Second))
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if job.Status != domain.JobProcessing {
		t.Errorf("claimed job status = %q, want processing", job.Status)
	}

	// The lease is expired, so a second worker should be able to reclaim it.
	job2, err := store.Jobs().Claim(ctx, "worker-B", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("reclaim after lease expiry: %v", err)
	}
	if job2.ID != job.ID {
		t.Errorf("reclaimed job id = %q, want %q", job2.ID, job.ID)
	}
}

// TestWorkerProcessesSummaryJob verifies that a queued summary job is claimed
// and distilled by the Worker's SummaryService, and the result is persisted.
func TestWorkerProcessesSummaryJob(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, t.TempDir()+"/summary-worker.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	summaries := NewSummaryService(&summaryModelStub{}, store, UUID)
	turns := []SummaryTurn{
		{Speaker: "Alice", DiaID: "D1:3", Text: "I adopted a greyhound last week", SessionDate: "1 March 2023"},
	}
	if err := summaries.Enqueue(ctx, "proj", "conv-s", turns); err != nil {
		t.Fatal(err)
	}

	// Worker with only SummaryService (no ingest needed for a summary job).
	worker := NewWorker(store, nil, slog.Default(), WorkerOptions{}).WithSummaryService(summaries)
	if !worker.step(ctx) {
		t.Fatal("worker did not process the summary job")
	}

	hits, err := store.Summaries().Search(ctx, "greyhound", "proj/Alice", "conv-s", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || len(hits[0].DiaIDs) == 0 || hits[0].DiaIDs[0] != "D1:3" {
		t.Fatalf("expected distilled summary with dia_id D1:3, got %+v", hits)
	}

	// Job must be marked complete.
	var status string
	if err := store.DB().QueryRowContext(ctx, `SELECT status FROM jobs LIMIT 1`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != string(domain.JobSucceeded) {
		t.Errorf("job status = %q, want %q", status, domain.JobSucceeded)
	}
}
