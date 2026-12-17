package ops

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestLeaseExclusiveAcquireAndFencing(t *testing.T) {
	clock := newFakeClock()
	m := NewLeaseManager(clock.Now)
	if err := m.Enqueue("job-1", "idem-1", 3); err != nil {
		t.Fatal(err)
	}
	lease, err := m.Acquire("worker-1", "job-1", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if lease.Generation != 1 || lease.WorkerID != "worker-1" {
		t.Fatalf("unexpected lease: %+v", lease)
	}
	if _, err := m.Acquire("worker-2", "job-1", 10*time.Second); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("second acquire err = %v, want ErrLeaseHeld", err)
	}
	if err := m.Renew("worker-2", "job-1", 10*time.Second); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("foreign renew err = %v, want ErrLeaseLost", err)
	}

	// Crash point: the first worker stops heartbeating and its lease expires.
	clock.Advance(11 * time.Second)
	if err := m.Renew("worker-1", "job-1", 10*time.Second); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired renew err = %v, want ErrLeaseLost", err)
	}
	if err := m.Complete("worker-1", "job-1", "stale", nil); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired complete err = %v, want ErrLeaseLost", err)
	}

	reclaimed, err := m.Acquire("worker-2", "job-1", 10*time.Second)
	if err != nil {
		t.Fatalf("reclaim after crash: %v", err)
	}
	if reclaimed.Generation <= lease.Generation {
		t.Errorf("reclaim generation = %d, want > %d", reclaimed.Generation, lease.Generation)
	}
	// The superseded worker must still be fenced out by generation/identity.
	if err := m.Complete("worker-1", "job-1", "stale", nil); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("fenced complete err = %v, want ErrLeaseLost", err)
	}
	if err := m.Complete("worker-2", "job-1", "fresh", nil); err != nil {
		t.Fatalf("current owner complete: %v", err)
	}
	snap, err := m.Snapshot("job-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "succeeded" || snap.Result != "fresh" || snap.HasLease {
		t.Fatalf("unexpected final snapshot: %+v", snap)
	}
	if snap.Attempts != 2 {
		t.Errorf("attempts = %d, want 2 (crash replay increments)", snap.Attempts)
	}
}

func TestLeaseRenewExtendsExpiry(t *testing.T) {
	clock := newFakeClock()
	m := NewLeaseManager(clock.Now)
	if err := m.Enqueue("job-2", "idem-2", 3); err != nil {
		t.Fatal(err)
	}
	lease, err := m.Acquire("worker-1", "job-2", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	originalExpiry := lease.ExpiresAt
	clock.Advance(3 * time.Second)
	if err := m.Renew("worker-1", "job-2", 5*time.Second); err != nil {
		t.Fatalf("renew: %v", err)
	}
	// Without renewal the lease would have expired at t0+5s; with renewal it
	// is valid until t0+8s. The caller's snapshot of the lease is unchanged.
	clock.Advance(4 * time.Second)
	if err := m.Complete("worker-1", "job-2", "done", nil); err != nil {
		t.Fatalf("complete after renewal: %v", err)
	}
	if !originalExpiry.Equal(time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC)) {
		t.Errorf("caller lease snapshot mutated: %s", originalExpiry)
	}
}

func TestRetryBackoffAndTerminalFailure(t *testing.T) {
	if got := RetryBackoff(1); got != 2*time.Second {
		t.Errorf("RetryBackoff(1) = %s, want 2s", got)
	}
	if got := RetryBackoff(4); got != 16*time.Second {
		t.Errorf("RetryBackoff(4) = %s, want 16s", got)
	}
	if got := RetryBackoff(9); got != 30*time.Second {
		t.Errorf("RetryBackoff(9) = %s, want capped 30s", got)
	}

	clock := newFakeClock()
	m := NewLeaseManager(clock.Now)
	if err := m.Enqueue("job-3", "idem-3", 3); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if _, err := m.Acquire("worker-1", "job-3", 10*time.Second); err != nil {
			t.Fatalf("acquire attempt %d: %v", attempt, err)
		}
		retryAt, terminal, err := m.Fail("worker-1", "job-3", errors.New("boom"))
		if err != nil {
			t.Fatalf("fail attempt %d: %v", attempt, err)
		}
		wantTerminal := attempt == 3
		if terminal != wantTerminal {
			t.Fatalf("attempt %d terminal = %v, want %v", attempt, terminal, wantTerminal)
		}
		if !wantTerminal {
			wantRetryAt := clock.Now().Add(RetryBackoff(attempt))
			if !retryAt.Equal(wantRetryAt) {
				t.Errorf("retryAt = %s, want %s", retryAt, wantRetryAt)
			}
			if _, err := m.Acquire("worker-1", "job-3", 10*time.Second); !errors.Is(err, ErrNotYetAvailable) {
				t.Errorf("acquire during backoff err = %v, want ErrNotYetAvailable", err)
			}
			clock.Advance(RetryBackoff(attempt))
		}
	}
	snap, _ := m.Snapshot("job-3")
	if snap.Status != "failed" || snap.LastError != "boom" {
		t.Fatalf("unexpected terminal snapshot: %+v", snap)
	}
	if _, err := m.Acquire("worker-1", "job-3", 10*time.Second); !errors.Is(err, ErrJobTerminal) {
		t.Fatalf("acquire terminal err = %v, want ErrJobTerminal", err)
	}
}

func TestGracefulReleaseRequeuesImmediately(t *testing.T) {
	clock := newFakeClock()
	m := NewLeaseManager(clock.Now)
	for _, id := range []string{"job-4a", "job-4b"} {
		if err := m.Enqueue(id, "idem-"+id, 3); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Acquire("worker-1", id, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Release("worker-1", "job-4a"); err != nil {
		t.Fatal(err)
	}
	if released := m.ReleaseAll("worker-1"); released != 1 {
		t.Fatalf("ReleaseAll released %d jobs, want 1", released)
	}
	for _, id := range []string{"job-4a", "job-4b"} {
		if _, err := m.Acquire("worker-2", id, time.Hour); err != nil {
			t.Fatalf("reacquire %s after shutdown: %v", id, err)
		}
	}
}

func TestEnqueueRejectsDuplicateIdempotencyKey(t *testing.T) {
	m := NewLeaseManager(time.Now)
	if err := m.Enqueue("job-5", "same-key", 3); err != nil {
		t.Fatal(err)
	}
	if err := m.Enqueue("job-6", "same-key", 3); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate key err = %v, want ErrDuplicateKey", err)
	}
	if err := m.Enqueue("job-7", "", 3); err == nil {
		t.Fatal("empty idempotency key should be rejected")
	}
}

func TestIdempotencyLedgerReplaySafety(t *testing.T) {
	ledger := NewIdempotencyLedger()
	var calls int
	fn := func() (any, error) {
		calls++
		return "result", nil
	}
	result, executed, err := ledger.ExecuteOnce("op-key", fn)
	if err != nil || !executed || result != "result" || calls != 1 {
		t.Fatalf("first execution: result=%v executed=%v err=%v calls=%d", result, executed, err, calls)
	}
	result, executed, err = ledger.ExecuteOnce("op-key", fn)
	if err != nil || executed || result != "result" || calls != 1 {
		t.Fatalf("replay: result=%v executed=%v err=%v calls=%d", result, executed, err, calls)
	}
	if _, executed, _ := ledger.ExecuteOnce("other-key", fn); !executed || calls != 2 {
		t.Fatalf("distinct key did not execute: executed=%v calls=%d", executed, calls)
	}

	// A failed attempt must not be memoized; replay is allowed to retry.
	failures := 0
	_, executed, err = ledger.ExecuteOnce("retry-key", func() (any, error) {
		failures++
		if failures == 1 {
			return nil, errors.New("transient")
		}
		return "recovered", nil
	})
	if err == nil || !executed || ledger.Has("retry-key") {
		t.Fatalf("failed attempt was memoized: err=%v executed=%v", err, executed)
	}
	value, executed, err := ledger.ExecuteOnce("retry-key", func() (any, error) { return "recovered", nil })
	if err != nil || !executed || value != "recovered" {
		t.Fatalf("retry after failure: value=%v executed=%v err=%v", value, executed, err)
	}
}

func TestConcurrentReplayExecutesOnlyOnce(t *testing.T) {
	ledger := NewIdempotencyLedger()
	var calls int64
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := ledger.ExecuteOnce("concurrent-key", func() (any, error) {
				atomic.AddInt64(&calls, 1)
				return "ok", nil
			})
			if err != nil {
				t.Errorf("concurrent replay: %v", err)
			}
		}()
	}
	wg.Wait()
	if calls != 1 {
		t.Fatalf("side effect ran %d times, want exactly 1", calls)
	}
}
