package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

func newTriggerFixture(t *testing.T, tokenThreshold int, idleAfter time.Duration) (*SummaryTrigger, *sqlite.Store) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), t.TempDir()+"/trigger.db")
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { store.Close() })
	summaries := NewSummaryService(&summaryModelStub{}, store, UUID)
	trig := NewSummaryTrigger(store, summaries,
		SummaryTriggerOptions{TokenThreshold: tokenThreshold, IdleAfter: idleAfter, CheckInterval: time.Hour}, nil)
	return trig, store
}

func countJobs(t *testing.T, store *sqlite.Store) int {
	t.Helper()
	var n int
	rows, err := store.DB().Query(`SELECT COUNT(*) FROM jobs WHERE job_type = ?`, JobTypeSummary)
	if err != nil { t.Fatal(err) }
	defer rows.Close()
	for rows.Next() { rows.Scan(&n) }
	return n
}

// TestTriggerTokenThreshold verifies that accumulating enough tokens enqueues
// exactly one summary job and clears the pending state.
func TestTriggerTokenThreshold(t *testing.T) {
	ctx := context.Background()
	trig, store := newTriggerFixture(t, 100, time.Hour)

	turn := storage.SummaryTurn{Speaker: "Alice", DiaID: "D1:1", Text: "a fairly long sentence with many many characters", SessionDate: "1 March 2023"}
	if err := trig.Observe(ctx, "p", "c", turn); err != nil { t.Fatal(err) }

	// Each turn ~15 tokens; 8 turns > 100.
	for i := 0; i < 8; i++ {
		if err := trig.Observe(ctx, "p", "c", turn); err != nil { t.Fatal(err) }
	}

	if jobs := countJobs(t, store); jobs != 0 { t.Fatalf("fired before Check: %d jobs", jobs) }
	n, err := trig.Check(ctx)
	if err != nil { t.Fatal(err) }
	if n != 1 { t.Fatalf("Check enqueued %d jobs, want 1", n) }
	if jobs := countJobs(t, store); jobs != 1 { t.Fatalf("jobs = %d, want 1", jobs) }

	// Pending state cleared: a second Check must not fire again.
	n, err = trig.Check(ctx)
	if err != nil { t.Fatal(err) }
	if n != 0 { t.Errorf("second Check fired %d jobs, want 0", n) }
}

// TestTriggerIdleThreshold verifies idle firing and that no fire happens
// before the idle window elapses.
func TestTriggerIdleThreshold(t *testing.T) {
	ctx := context.Background()
	trig, store := newTriggerFixture(t, 100000, time.Hour) // token threshold unreachable
	now := time.Now()
	trig.now = func() time.Time { return now }

	turn := storage.SummaryTurn{Speaker: "Bob", DiaID: "D1:1", Text: "short", SessionDate: "1 March 2023"}
	if err := trig.Observe(ctx, "p", "c", turn); err != nil { t.Fatal(err) }

	if n, _ := trig.Check(ctx); n != 0 { t.Fatalf("fired before idle window: %d", n) }

	// Advance clock past the idle window.
	now = now.Add(2 * time.Hour)
	n, err := trig.Check(ctx)
	if err != nil { t.Fatal(err) }
	if n != 1 { t.Fatalf("idle Check enqueued %d jobs, want 1", n) }
	if jobs := countJobs(t, store); jobs != 1 { t.Fatalf("jobs = %d, want 1", jobs) }
}

// TestTriggerNoFireWhenEmpty verifies an empty pending scope never fires.
func TestTriggerNoFireWhenEmpty(t *testing.T) {
	ctx := context.Background()
	trig, _ := newTriggerFixture(t, 10, time.Millisecond)
	if n, err := trig.Check(ctx); err != nil || n != 0 {
		t.Fatalf("empty scope fired %d jobs (err=%v)", n, err)
	}
}

func TestTriggerConcurrentObserveAcrossSQLiteConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "shared-summary.db")
	storeA, err := sqlite.Open(ctx, path)
	if err != nil { t.Fatal(err) }
	defer storeA.Close()
	storeB, err := sqlite.Open(ctx, path)
	if err != nil { t.Fatal(err) }
	defer storeB.Close()

	triggerA := NewSummaryTrigger(storeA, NewSummaryService(&summaryModelStub{}, storeA, UUID),
		SummaryTriggerOptions{TokenThreshold: 100000, IdleAfter: time.Hour}, nil)
	triggerB := NewSummaryTrigger(storeB, NewSummaryService(&summaryModelStub{}, storeB, UUID),
		SummaryTriggerOptions{TokenThreshold: 100000, IdleAfter: time.Hour}, nil)

	const count = 48
	errs := make(chan error, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			trigger := triggerA
			if i%2 == 1 { trigger = triggerB }
			errs <- trigger.Observe(ctx, "agent-shared", "project-shared", storage.SummaryTurn{
				Speaker: "Agent", DiaID: fmt.Sprintf("turn-%02d", i),
				Text: "A concurrent turn must never overwrite another turn.",
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil { t.Errorf("concurrent Observe: %v", err) }
	}
	pending, err := storeA.SummaryPending().List(ctx)
	if err != nil { t.Fatal(err) }
	if len(pending) != 1 { t.Fatalf("pending scopes = %d, want 1", len(pending)) }
	if len(pending[0].Turns) != count { t.Fatalf("pending turns = %d, want %d", len(pending[0].Turns), count) }
	seen := make(map[string]bool, count)
	for _, turn := range pending[0].Turns {
		if seen[turn.DiaID] { t.Errorf("duplicate pending turn %q", turn.DiaID) }
		seen[turn.DiaID] = true
	}
}

func TestTriggerConcurrentCheckEnqueuesOneJobAcrossSQLiteConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "shared-check.db")
	storeA, err := sqlite.Open(ctx, path)
	if err != nil { t.Fatal(err) }
	defer storeA.Close()
	storeB, err := sqlite.Open(ctx, path)
	if err != nil { t.Fatal(err) }
	defer storeB.Close()

	triggerA := NewSummaryTrigger(storeA, NewSummaryService(&summaryModelStub{}, storeA, UUID),
		SummaryTriggerOptions{TokenThreshold: 1, IdleAfter: time.Hour}, nil)
	triggerB := NewSummaryTrigger(storeB, NewSummaryService(&summaryModelStub{}, storeB, UUID),
		SummaryTriggerOptions{TokenThreshold: 1, IdleAfter: time.Hour}, nil)
	if err := triggerA.Observe(ctx, "agent-a", "project-a", storage.SummaryTurn{
		Speaker: "Agent", DiaID: "turn-1", Text: "A turn that immediately crosses the threshold.",
	}); err != nil { t.Fatal(err) }

	results := make(chan int, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, trigger := range []*SummaryTrigger{triggerA, triggerB} {
		wg.Add(1)
		go func(trigger *SummaryTrigger) {
			defer wg.Done()
			n, err := trigger.Check(ctx)
			results <- n
			errs <- err
		}(trigger)
	}
	wg.Wait()
	close(results)
	close(errs)
	total := 0
	for err := range errs { if err != nil { t.Errorf("concurrent Check: %v", err) } }
	for n := range results { total += n }
	if total != 1 { t.Fatalf("concurrent Checks reported %d enqueues, want 1", total) }
	if jobs := countJobs(t, storeA); jobs != 1 { t.Fatalf("summary jobs = %d, want 1", jobs) }
	pending, err := storeA.SummaryPending().List(ctx)
	if err != nil { t.Fatal(err) }
	if len(pending) != 0 { t.Fatalf("pending scopes after Check = %d, want 0", len(pending)) }
}

func TestTriggerCheckRollsBackPendingBatchWhenJobEnqueueFails(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "summary-rollback.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	now := time.Now().UTC()
	existing := &domain.Job{ID: domain.ID("duplicate-summary-job"), JobType: JobTypeSummary,
		Status: domain.JobPending, MaxAttempts: 3, AvailableAt: now, CreatedAt: now, UpdatedAt: now}
	if err := store.Jobs().Create(ctx, existing); err != nil { t.Fatal(err) }
	fixedID := func() domain.ID { return existing.ID }
	trigger := NewSummaryTrigger(store, NewSummaryService(&summaryModelStub{}, store, fixedID),
		SummaryTriggerOptions{TokenThreshold: 1, IdleAfter: time.Hour}, nil)
	if err := trigger.Observe(ctx, "agent-a", "project-a", storage.SummaryTurn{
		Speaker: "Agent", DiaID: "turn-rollback", Text: "This batch must survive failed enqueue.",
	}); err != nil { t.Fatal(err) }
	if _, err := trigger.Check(ctx); err == nil { t.Fatal("expected enqueue conflict to fail Check") }

	pending, err := store.SummaryPending().List(ctx)
	if err != nil { t.Fatal(err) }
	if len(pending) != 1 || len(pending[0].Turns) != 1 {
		t.Fatalf("pending batch after rollback = %+v; want one retained turn", pending)
	}
	if jobs := countJobs(t, store); jobs != 1 { t.Fatalf("summary jobs = %d, want pre-existing job only", jobs) }
}

var _ = domain.ID("")
