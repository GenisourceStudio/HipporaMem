package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
	"hippora/internal/storage"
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
	worker := NewWorker(store, svc, nil, WorkerOptions{PollInterval: time.Second, LeaseTTL: time.Minute})
	// First step: job fails and goes to retrying (attempt 1 < max 3).
	if !worker.step(ctx) {
		t.Fatal("expected worker to claim a job")
	}
	var retryPayload string
	if err := store.DB().QueryRowContext(ctx, `SELECT payload_json FROM jobs LIMIT 1`).Scan(&retryPayload); err != nil {
		t.Fatal(err)
	}
	if retryPayload == "{}" || retryPayload == "" {
		t.Fatal("retryable job payload was cleared before retry")
	}
	evt, err := store.Events().Get(ctx, domain.ID(res.EventID))
	if err != nil { t.Fatal(err) }
	if evt.ProcessingStatus != "pending" { t.Fatalf("event status during retry = %q, want pending", evt.ProcessingStatus) }

	// A retrying job whose available_at is in the future should not be claimable.
	job, err := store.Jobs().Claim(ctx, "w2", time.Now().Add(time.Minute))
	if err == nil {
		t.Errorf("retrying job with future available_at should not be claimable; got job %v", job.ID)
	}
	// Once the backoff has expired, retrying must become claimable.
	if _, err := store.DB().ExecContext(ctx,
		`UPDATE jobs SET available_at = ? WHERE status = 'retrying'`,
		time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("expire retry backoff: %v", err)
	}
	retried, err := store.Jobs().Claim(ctx, "w2", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("claim due retrying job: %v", err)
	}
	if retried.Status != domain.JobProcessing || retried.AttemptCount != 2 {
		t.Fatalf("retried job = status %q attempt %d; want processing attempt 2", retried.Status, retried.AttemptCount)
	}
	if err := store.Jobs().Complete(ctx, retried.ID, "w2"); err != nil {
		t.Fatalf("complete claimed retry: %v", err)
	}
	var completedPayload string
	if err := store.DB().QueryRowContext(ctx, `SELECT payload_json FROM jobs WHERE id = ?`, retried.ID.String()).Scan(&completedPayload); err != nil {
		t.Fatal(err)
	}
	if completedPayload != "{}" {
		t.Fatalf("completed job payload = %q, want empty JSON object", completedPayload)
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
	if err := store.Jobs().Complete(ctx, job.ID, "worker-A"); !errors.Is(err, storage.ErrLeaseLost) {
		t.Fatalf("stale worker completion error = %v, want ErrLeaseLost", err)
	}
	if err := store.Jobs().RenewLease(ctx, job.ID, "worker-A", time.Now().Add(time.Minute)); !errors.Is(err, storage.ErrLeaseLost) {
		t.Fatalf("stale worker renewal error = %v, want ErrLeaseLost", err)
	}
	if err := store.Jobs().Complete(ctx, job2.ID, "worker-B"); err != nil {
		t.Fatalf("current lease owner could not complete job: %v", err)
	}
}

func TestWorkerMarksExhaustedJobsFailed(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	svc := NewIngestService(store, &fakeModel{err: errShouldNotCall}, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{AgentID: "attempt-limit", ProjectID: "project"},
		Content: ContentInput{Text: "This event will fail processing."},
	})
	if err != nil { t.Fatalf("ingest: %v", err) }
	worker := NewWorker(store, svc, nil, WorkerOptions{LeaseTTL: time.Minute})
	for attempt := 1; attempt <= 3; attempt++ {
		if !worker.step(ctx) {
			t.Fatalf("worker did not process attempt %d", attempt)
		}
		if attempt < 3 {
			if _, err := store.DB().ExecContext(ctx,
				`UPDATE jobs SET available_at = ? WHERE status = 'retrying'`,
				time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)); err != nil {
				t.Fatalf("make retry %d due: %v", attempt+1, err)
			}
		}
	}
	var status, workerID, payload string
	if err := store.DB().QueryRowContext(ctx, `SELECT status, worker_id, payload_json FROM jobs LIMIT 1`).Scan(&status, &workerID, &payload); err != nil {
		t.Fatal(err)
	}
	if status != string(domain.JobFailed) {
		t.Fatalf("terminal job status = %q, want failed", status)
	}
	if workerID != "" {
		t.Fatalf("terminal job still has worker_id %q", workerID)
	}
	if payload != "{}" {
		t.Fatalf("terminal failed job payload = %q, want empty JSON object", payload)
	}
	evt, err := store.Events().Get(ctx, domain.ID(res.EventID))
	if err != nil { t.Fatal(err) }
	if evt.ProcessingStatus != "failed" { t.Fatalf("terminal event status = %q, want failed", evt.ProcessingStatus) }
}

func TestWorkerRenewsLongRunningLease(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	started := make(chan struct{})
	release := make(chan struct{})
	model := &fakeModel{result: &domain.ExtractionResult{}, started: started, wait: release}
	svc := NewIngestService(store, model, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{AgentID: "slow-agent", ProjectID: "project"},
		Content: ContentInput{Text: "This model call intentionally runs longer than the lease."},
	})
	if err != nil { t.Fatalf("ingest: %v", err) }

	leaseTTL := time.Second
	worker := NewWorker(store, svc, nil, WorkerOptions{LeaseTTL: leaseTTL, PollInterval: time.Millisecond})
	done := make(chan bool, 1)
	go func() { done <- worker.step(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("model call did not start")
	}
	time.Sleep(2500 * time.Millisecond) // allow multiple heartbeat renewals under -race

	if _, err := store.Jobs().Claim(ctx, "worker-B", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("another worker reclaimed a job whose lease should have been renewed")
	}
	close(release)
	select {
	case processed := <-done:
		if !processed {
			t.Fatal("worker did not report processing work")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not finish after model call was released")
	}
	var status, payload string
	if err := store.DB().QueryRowContext(ctx, `SELECT status, payload_json FROM jobs LIMIT 1`).Scan(&status, &payload); err != nil {
		t.Fatal(err)
	}
	if status != string(domain.JobSucceeded) {
		t.Fatalf("job status = %q, want succeeded", status)
	}
	if payload != "{}" {
		t.Fatalf("succeeded job payload = %q, want empty JSON object", payload)
	}
	evt, err := store.Events().Get(ctx, domain.ID(res.EventID))
	if err != nil { t.Fatal(err) }
	if evt.ProcessingStatus != "processed" { t.Fatalf("successful event status = %q, want processed", evt.ProcessingStatus) }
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

func TestWorkerExpiredFinalLeaseClearsPayload(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	svc := NewIngestService(store, &fakeModel{result: &domain.ExtractionResult{}}, UUID, nil, nil)
	res, err := svc.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{AgentID: "expired-final", ProjectID: "project"},
		Content: ContentInput{Text: "This payload must be purged after the final lease expires."},
	})
	if err != nil { t.Fatalf("ingest: %v", err) }
	if _, err := store.DB().ExecContext(ctx, "UPDATE jobs SET status = 'processing', attempt_count = max_attempts, worker_id = 'abandoned-worker', locked_at = ?", time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("expire final lease: %v", err)
	}
	if _, err := store.Jobs().Claim(ctx, "replacement-worker", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("claim unexpectedly returned an exhausted final-attempt job")
	}
	var status, payload string
	if err := store.DB().QueryRowContext(ctx, "SELECT status, payload_json FROM jobs LIMIT 1").Scan(&status, &payload); err != nil {
		t.Fatal(err)
	}
	if status != string(domain.JobFailed) {
		t.Fatalf("expired final-attempt status = %q, want failed", status)
	}
	if payload != "{}" {
		t.Fatalf("expired final-attempt payload = %q, want empty JSON object", payload)
	}
	evt, err := store.Events().Get(ctx, domain.ID(res.EventID))
	if err != nil { t.Fatal(err) }
	if evt.ProcessingStatus != "failed" { t.Fatalf("expired final-attempt event status = %q, want failed", evt.ProcessingStatus) }
}
