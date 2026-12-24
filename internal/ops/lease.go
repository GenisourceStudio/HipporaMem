package ops

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// This file models the lease/retry/idempotency semantics that the worker must
// guarantee for INF-005. It is deliberately storage-free and clock-injected so
// crash points (lease expiry, fence loss, replay after shutdown) can be tested
// deterministically. It mirrors the legacy app Worker + sqlite job store
// contract: claim increments an attempt, renew is fenced by worker identity,
// an expired lease is reclaimable, and a superseded worker can never complete
// the job.

var (
	// ErrLeaseHeld means another worker owns an unexpired lease.
	ErrLeaseHeld = errors.New("job is actively leased")
	// ErrLeaseLost means the caller's lease expired or was fenced away.
	ErrLeaseLost = errors.New("worker no longer holds the lease")
	// ErrNotYetAvailable means a retrying job is inside its backoff window.
	ErrNotYetAvailable = errors.New("job retry is not yet available")
	// ErrJobTerminal means the job already succeeded or exhausted retries.
	ErrJobTerminal = errors.New("job is in a terminal state")
	// ErrJobNotFound means the job ID was never enqueued.
	ErrJobNotFound = errors.New("job not found")
	// ErrDuplicateKey means the idempotency key was already used.
	ErrDuplicateKey = errors.New("idempotency key already enqueued")
)

// Lease is a fenced claim on a job. Generation changes on every successful
// acquire, so a stale worker holding an old generation cannot renew or
// complete after a crash recovery reclaims the job.
type Lease struct {
	JobID      string
	WorkerID   string
	Generation int64
	AcquiredAt time.Time
	ExpiresAt  time.Time
}

type jobState struct {
	id          string
	idempotency string
	attempts    int
	maxAttempts int
	status      string // pending, processing, retrying, succeeded, failed
	generation  int64  // fence generation, incremented on every claim
	lease       *Lease
	availableAt time.Time
	lastError   string
	result      string
}

// LeaseManager is an in-memory model of a durable job lease table.
func NewLeaseManager(now func() time.Time) *LeaseManager {
	if now == nil {
		now = time.Now
	}
	return &LeaseManager{
		now:   now,
		jobs:  map[string]*jobState{},
		byKey: map[string]string{},
	}
}

type LeaseManager struct {
	mu    sync.Mutex
	now   func() time.Time
	jobs  map[string]*jobState
	byKey map[string]string
}

// Enqueue records a job once by idempotency key. Re-enqueueing the same key
// is a no-op when the original job is identical, otherwise it is rejected.
func (m *LeaseManager) Enqueue(id, idempotencyKey string, maxAttempts int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || idempotencyKey == "" {
		return fmt.Errorf("job id and idempotency key are required")
	}
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	if existing, ok := m.byKey[idempotencyKey]; ok {
		if existing != id {
			return ErrDuplicateKey
		}
		return nil
	}
	if _, exists := m.jobs[id]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateKey, id)
	}
	m.jobs[id] = &jobState{
		id: id, idempotency: idempotencyKey, maxAttempts: maxAttempts,
		status: "pending", availableAt: m.now(),
	}
	m.byKey[idempotencyKey] = id
	return nil
}

// Acquire claims a job for ttl. A crashed worker's expired lease is
// reclaimable; every successful claim increments the attempt counter and
// bumps the fence generation.
func (m *LeaseManager) Acquire(workerID, jobID string, ttl time.Duration) (Lease, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if workerID == "" {
		return Lease{}, fmt.Errorf("worker id is required")
	}
	if ttl <= 0 {
		return Lease{}, fmt.Errorf("lease ttl must be positive")
	}
	job, ok := m.jobs[jobID]
	if !ok {
		return Lease{}, ErrJobNotFound
	}
	now := m.now()
	switch job.status {
	case "succeeded", "failed":
		return Lease{}, ErrJobTerminal
	case "processing":
		if job.lease == nil {
			return Lease{}, fmt.Errorf("processing job has no lease: %s", jobID)
		}
		if job.lease.ExpiresAt.After(now) {
			return Lease{}, fmt.Errorf("%w: %s", ErrLeaseHeld, jobID)
		}
		// Crash recovery: an expired lease is re-claimable. Clear it so the
		// old worker's fence is invalidated before the new generation is set.
		job.lease = nil
	case "retrying":
		if job.availableAt.After(now) {
			return Lease{}, fmt.Errorf("%w: %s", ErrNotYetAvailable, jobID)
		}
	}
	job.generation++
	lease := Lease{
		JobID: jobID, WorkerID: workerID,
		Generation: job.generation, AcquiredAt: now, ExpiresAt: now.Add(ttl),
	}
	job.lease = &lease
	job.status = "processing"
	job.attempts++
	return lease, nil
}

// Renew extends an unexpired lease. A worker whose lease has already expired
// has lost ownership and must not be allowed to extend it.
func (m *LeaseManager) Renew(workerID, jobID string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, err := m.ownedJob(workerID, jobID)
	if err != nil {
		return err
	}
	now := m.now()
	lease := *job.lease // copy so a failed renewal cannot mutate observed state
	lease.ExpiresAt = now.Add(ttl)
	job.lease = &lease
	return nil
}

// Release is the graceful-shutdown path: the job returns to the queue
// immediately without consuming an attempt, because the work may be replayed.
func (m *LeaseManager) Release(workerID, jobID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.ownedJob(workerID, jobID); err != nil {
		return err
	}
	job := m.jobs[jobID]
	job.status = "retrying"
	job.availableAt = m.now()
	job.lease = nil
	return nil
}

// ReleaseAll releases every job currently owned by workerID. It is used at
// shutdown so in-flight work is replayed rather than stranded until lease
// expiry.
func (m *LeaseManager) ReleaseAll(workerID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	released := 0
	for _, job := range m.jobs {
		if job.status == "processing" && job.lease != nil && job.lease.WorkerID == workerID {
			job.status = "retrying"
			job.availableAt = m.now()
			job.lease = nil
			released++
		}
	}
	return released
}

// Complete records a successful result and publishes it to the idempotency
// ledger. Only the active lease owner may complete a job.
func (m *LeaseManager) Complete(workerID, jobID, result string, ledger *IdempotencyLedger) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.ownedJob(workerID, jobID); err != nil {
		return err
	}
	job := m.jobs[jobID]
	job.status = "succeeded"
	job.result = result
	job.lease = nil
	if ledger != nil {
		_, _, _ = ledger.ExecuteOnce(job.idempotency, func() (any, error) { return result, nil })
	}
	return nil
}

// Fail requeues the job with capped exponential backoff, or fails it
// terminally once the attempt budget is exhausted.
func (m *LeaseManager) Fail(workerID, jobID string, cause error) (retryAt time.Time, terminal bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, e := m.ownedJob(workerID, jobID); e != nil {
		return time.Time{}, false, e
	}
	job := m.jobs[jobID]
	message := "unknown failure"
	if cause != nil {
		message = cause.Error()
	}
	job.lastError = message
	job.lease = nil
	terminal = job.attempts >= job.maxAttempts
	if terminal {
		job.status = "failed"
		return time.Time{}, true, nil
	}
	job.status = "retrying"
	retryAt = m.now().Add(RetryBackoff(job.attempts))
	job.availableAt = retryAt
	return retryAt, false, nil
}

// Snapshot is a read-only view used by tests and recovery tooling.
type JobSnapshot struct {
	ID          string
	Idempotency string
	Status      string
	Attempts    int
	MaxAttempts int
	AvailableAt time.Time
	LastError   string
	Result      string
	Lease       Lease
	HasLease    bool
}

func (m *LeaseManager) Snapshot(jobID string) (JobSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return JobSnapshot{}, ErrJobNotFound
	}
	snap := JobSnapshot{
		ID: job.id, Idempotency: job.idempotency, Status: job.status,
		Attempts: job.attempts, MaxAttempts: job.maxAttempts,
		AvailableAt: job.availableAt, LastError: job.lastError, Result: job.result,
	}
	if job.lease != nil {
		snap.Lease = *job.lease
		snap.HasLease = true
	}
	return snap, nil
}

func (m *LeaseManager) ownedJob(workerID, jobID string) (*jobState, error) {
	job, ok := m.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	if job.status != "processing" || job.lease == nil {
		return nil, fmt.Errorf("%w: job %s is not processing", ErrLeaseLost, jobID)
	}
	if job.lease.WorkerID != workerID {
		return nil, fmt.Errorf("%w: job %s is owned by %q", ErrLeaseLost, jobID, job.lease.WorkerID)
	}
	if !job.lease.ExpiresAt.After(m.now()) {
		return nil, fmt.Errorf("%w: job %s lease expired", ErrLeaseLost, jobID)
	}
	return job, nil
}

// RetryBackoff mirrors the legacy worker's capped exponential schedule: the
// first failed attempt waits 2s, then 4s, 8s, 16s, 30s, 30s...
func RetryBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt
	if shift > 5 {
		shift = 5
	}
	d := time.Duration(1<<uint(shift)) * time.Second
	if d > 30*time.Second {
		return 30 * time.Second
	}
	return d
}

// IdempotencyLedger is an at-least-once replay guard. A successful result is
// memoized under the operation idempotency key; a replay returns the cached
// result without executing the side effect a second time. Failures are not
// memoized, so a crashed attempt can be safely retried.
type IdempotencyLedger struct {
	mu      sync.Mutex
	results map[string]any
}

func NewIdempotencyLedger() *IdempotencyLedger {
	return &IdempotencyLedger{results: map[string]any{}}
}

// ExecuteOnce runs fn at most once for a given key. executed reports whether
// fn ran in this call, which lets callers prove replay safety in tests.
func (l *IdempotencyLedger) ExecuteOnce(key string, fn func() (any, error)) (result any, executed bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if value, ok := l.results[key]; ok {
		return value, false, nil
	}
	value, err := fn()
	if err != nil {
		return nil, true, err
	}
	l.results[key] = value
	return value, true, nil
}

func (l *IdempotencyLedger) Has(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.results[key]
	return ok
}
