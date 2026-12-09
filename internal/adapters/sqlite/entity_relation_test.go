package sqlite

import (
	"context"
	"testing"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// nowPlus returns now + d seconds (used for job lease timestamps).
func nowPlus(sec int) time.Time { return time.Now().Add(time.Duration(sec) * time.Second) }

func TestEntityRepo(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	e := &domain.Entity{
		ID:             domain.ID("e1"),
		EntityType:     "technology",
		CanonicalName:  "SQLite",
		NormalizedName: "sqlite",
		Aliases:        []string{"sqlite3"},
	}
	if err := s.Entities().Create(ctx, e); err != nil {
		t.Fatalf("create entity: %v", err)
	}

	got, err := s.Entities().Get(ctx, e.ID)
	if err != nil {
		t.Fatalf("get entity: %v", err)
	}
	if got.CanonicalName != "SQLite" {
		t.Errorf("name = %q", got.CanonicalName)
	}
	if len(got.Aliases) != 1 || got.Aliases[0] != "sqlite3" {
		t.Errorf("aliases = %v", got.Aliases)
	}

	// GetByNormalizedName.
	byName, err := s.Entities().GetByNormalizedName(ctx, "sqlite")
	if err != nil {
		t.Fatalf("get by name: %v", err)
	}
	if byName.ID != e.ID {
		t.Errorf("by name id = %q", byName.ID)
	}

	// Not found.
	if _, err := s.Entities().GetByNormalizedName(ctx, "nope"); err == nil {
		t.Error("expected not found")
	} else if _, ok := err.(*storage.ErrNotFound); !ok {
		t.Errorf("expected ErrNotFound, got %T", err)
	}
}

func TestRelationRepo(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	rel := &domain.Relation{
		ID:             domain.ID("r1"),
		FromObjectID:   domain.ID("m1"),
		FromObjectType: "memory",
		ToObjectID:     domain.ID("e1"),
		ToObjectType:   "entity",
		RelationType:   "mentions",
		Confidence:     0.9,
	}
	if err := s.Relations().Create(ctx, rel); err != nil {
		t.Fatalf("create relation: %v", err)
	}

	// Link memory-entity and list back.
	if err := s.Relations().LinkMemoryEntity(ctx, domain.ID("m1"), domain.ID("e1"), "mentions"); err != nil {
		t.Fatalf("link: %v", err)
	}
	memIDs, err := s.Relations().ListEntityMemories(ctx, domain.ID("e1"), 10)
	if err != nil {
		t.Fatalf("list entity memories: %v", err)
	}
	if len(memIDs) != 1 || memIDs[0] != domain.ID("m1") {
		t.Errorf("entity memories = %v, want [m1]", memIDs)
	}

	// Link again (idempotent via INSERT OR IGNORE).
	if err := s.Relations().LinkMemoryEntity(ctx, domain.ID("m1"), domain.ID("e1"), "mentions"); err != nil {
		t.Fatalf("re-link: %v", err)
	}
	memIDs, _ = s.Relations().ListEntityMemories(ctx, domain.ID("e1"), 10)
	if len(memIDs) != 1 {
		t.Errorf("after re-link entity memories = %v, want still 1", memIDs)
	}
}

func TestJobClaimCompleteFail(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	j := &domain.Job{
		ID:          domain.ID("j1"),
		JobType:     "formation",
		Status:      domain.JobPending,
		Payload:     map[string]any{"event_id": "e1"},
		MaxAttempts: 3,
	}
	if err := s.Jobs().Create(ctx, j); err != nil {
		t.Fatalf("create job: %v", err)
	}

	// Claim.
	claimed, err := s.Jobs().Claim(ctx, "w1", nowPlus(60))
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.ID != j.ID {
		t.Errorf("claimed id = %q", claimed.ID)
	}
	if claimed.Status != domain.JobProcessing {
		t.Errorf("claimed status = %q", claimed.Status)
	}
	if claimed.AttemptCount != 1 {
		t.Errorf("attempt count = %d, want 1", claimed.AttemptCount)
	}

	// Complete.
	if err := s.Jobs().Complete(ctx, j.ID, "w1"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	got, _ := s.Jobs().Get(ctx, j.ID)
	if got.Status != domain.JobSucceeded {
		t.Errorf("status after complete = %q", got.Status)
	}

	// Fail path: create another job and fail it.
	j2 := &domain.Job{ID: domain.ID("j2"), JobType: "formation", Status: domain.JobPending, MaxAttempts: 3}
	_ = s.Jobs().Create(ctx, j2)
	claimed2, err := s.Jobs().Claim(ctx, "w1", nowPlus(60))
	if err != nil {
		t.Fatalf("claim second job: %v", err)
	}
	if claimed2.ID != j2.ID {
		t.Fatalf("claimed second job = %s, want %s", claimed2.ID, j2.ID)
	}
	if err := s.Jobs().Fail(ctx, j2.ID, "w1", "boom", nowPlus(60), false); err != nil {
		t.Fatalf("fail: %v", err)
	}
	got2, _ := s.Jobs().Get(ctx, j2.ID)
	if got2.Status != domain.JobRetrying {
		t.Errorf("status after fail = %q, want retrying", got2.Status)
	}
	if got2.LastError != "boom" {
		t.Errorf("last error = %q", got2.LastError)
	}
}

func TestJobClaimUsesChronologicalTimestampOrdering(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// RFC3339Nano trims trailing fractional zeroes. A text comparison would
	// consider ".1Z" greater than ".123456Z", although 100ms is earlier.
	leaseAt := time.Date(2026, time.December, 9, 10, 0, 0, 100_000_000, time.UTC)
	now := time.Date(2026, time.December, 9, 10, 0, 0, 123_456_000, time.UTC)
	j := &domain.Job{
		ID: domain.ID("j-precision"),
		JobType: "formation",
		Status: domain.JobProcessing,
		AttemptCount: 1,
		MaxAttempts: 3,
		AvailableAt: now.Add(-time.Minute),
		LockedAt: &leaseAt,
	}
	if err := s.Jobs().Create(ctx, j); err != nil {
		t.Fatalf("create processing job: %v", err)
	}
	claimed, err := (&jobRepo{db: s.DB()}).claimAt(ctx, "worker-B", now.Add(time.Minute), now)
	if err != nil {
		t.Fatalf("claim job whose lease expired chronologically: %v", err)
	}
	if claimed.ID != j.ID || claimed.AttemptCount != 2 || claimed.WorkerID != "worker-B" {
		t.Fatalf("reclaimed job = %+v; want same job, attempt 2, worker-B", claimed)
	}
}

func TestJobClaimLeaseRecovery(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	j := &domain.Job{ID: domain.ID("j3"), JobType: "formation", Status: domain.JobPending, MaxAttempts: 3}
	_ = s.Jobs().Create(ctx, j)

	// Claim with an already-expired lease.
	_, err := s.Jobs().Claim(ctx, "w1", nowPlus(-1))
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	// A second worker can reclaim because the lease is expired.
	reclaimed, err := s.Jobs().Claim(ctx, "w2", nowPlus(60))
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if reclaimed.ID != j.ID {
		t.Errorf("reclaimed id = %q", reclaimed.ID)
	}
	if reclaimed.AttemptCount != 2 {
		t.Errorf("attempt count = %d, want 2", reclaimed.AttemptCount)
	}
}
