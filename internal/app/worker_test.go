package app

import (
	"context"
	"testing"
	"time"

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
