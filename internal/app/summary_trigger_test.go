package app

import (
	"context"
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

var _ = domain.ID("")
