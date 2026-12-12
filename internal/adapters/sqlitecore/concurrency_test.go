package sqlitecore

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"hippora/internal/core/domain"
)

func TestConcurrentMemoryWrites(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	const workers = 8
	const writesPerWorker = 6

	var wg sync.WaitGroup
	errs := make(chan error, workers*writesPerWorker)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < writesPerWorker; i++ {
				id := fmt.Sprintf("memory-%d-%d", worker, i)
				if err := store.CreateMemory(ctx, memory(id, "concurrent write")); err != nil {
					errs <- fmt.Errorf("%s: %w", id, err)
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Errorf("concurrent write failed: %v", err) }

	var count int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memories").Scan(&count); err != nil {
		t.Fatal(err)
	}
	expected := workers * writesPerWorker
	if count != expected { t.Fatalf("stored memories = %d, want %d", count, expected) }
}

func TestConcurrentOperationReplayCreatesOneLedgerEntry(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			op := domain.MemoryOperation{
				ID: domain.OperationID(fmt.Sprintf("operation-%d", i)),
				Type: domain.OperationMemoryCreated,
				TargetMemoryID: "memory-shared",
				ResultObjectID: "memory-shared",
				IdempotencyKey: "adapter/session/event-shared",
				Fingerprint: "fp-shared-memory",
				Status: domain.OperationApplied,
				Summary: "created shared memory",
			}
			if err := store.AppendOperation(ctx, op); err != nil { errs <- err }
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Errorf("idempotent replay failed: %v", err) }

	var count int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_operations WHERE idempotency_key=?", "adapter/session/event-shared").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 { t.Fatalf("operation rows = %d, want exactly one", count) }
}
