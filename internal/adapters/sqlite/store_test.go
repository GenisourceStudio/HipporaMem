package sqlite

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}


func TestOpenCreatesNestedDataDirectory(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "data", "nested", "hippora.db")

	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store with missing parent directories: %v", err)
	}
	defer store.Close()

	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("database file was not created: %v", err)
	}
	if _, err := store.Memories().List(ctx, domain.SearchFilter{}, nil, 10); err != nil {
		t.Fatalf("query freshly initialized database: %v", err)
	}
}

func TestMemoryCRUD(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	m := &domain.Memory{
		ID:              domain.ID("mem-1"),
		AgentID:         "agent-1",
		ProjectID:       "project-1",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "The project uses SQLite for its initial local edition.",
		Confidence:      0.96,
		Importance:      0.88,
		Status:          domain.StatusActive,
		CurrentVersion:  1,
	}
	if err := s.Memories().Create(ctx, m); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	got, err := s.Memories().Get(ctx, m.ID)
	if err != nil {
		t.Fatalf("get memory: %v", err)
	}
	if got.Content != m.Content {
		t.Errorf("content = %q, want %q", got.Content, m.Content)
	}
	if got.CognitiveType != m.CognitiveType || got.ContentCategory != m.ContentCategory {
		t.Errorf("classification mismatch: %s/%s", got.CognitiveType, got.ContentCategory)
	}
	if got.Confidence != m.Confidence || got.Importance != m.Importance {
		t.Errorf("confidence/importance mismatch")
	}

	// Logical delete must transition status, not remove the row.
	if err := s.Memories().Delete(ctx, m.ID); err != nil {
		t.Fatalf("delete memory: %v", err)
	}
	got, err = s.Memories().Get(ctx, m.ID)
	if err != nil {
		t.Fatalf("get after delete: %v", err)
	}
	if got.Status != domain.StatusDeleted {
		t.Errorf("status after delete = %q, want %q", got.Status, domain.StatusDeleted)
	}
}

func TestMemoryVersion(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	memID := domain.ID("mem-2")
	v1 := &domain.MemoryVersion{
		ID:              domain.ID("ver-1"),
		MemoryID:        memID,
		VersionNo:       1,
		Content:         "original content",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Status:          domain.StatusActive,
		ChangeType:      "create",
		SourceID:        domain.ID("src-1"),
		CreatedBy:       "agent-1",
	}
	v2 := *v1
	v2.ID = domain.ID("ver-2")
	v2.VersionNo = 2
	v2.Content = "refined content"
	v2.ChangeType = "refine"

	if err := s.Versions().Create(ctx, v1); err != nil {
		t.Fatalf("create v1: %v", err)
	}
	if err := s.Versions().Create(ctx, &v2); err != nil {
		t.Fatalf("create v2: %v", err)
	}

	list, err := s.Versions().List(ctx, memID)
	if err != nil {
		t.Fatalf("list versions: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list length = %d, want 2", len(list))
	}
	if list[0].VersionNo != 1 || list[1].VersionNo != 2 {
		t.Errorf("versions not ordered: %d, %d", list[0].VersionNo, list[1].VersionNo)
	}
}

func TestEventIdempotency(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	e := &domain.Event{
		ID: domain.ID("evt-1"), AgentID: "agent-1", EventType: "conversation_message",
		IdempotencyKey: "idem-1", PayloadHash: "hash-1",
		OccurredAt: time.Now().UTC(), ReceivedAt: time.Now().UTC(), ProcessingStatus: "received",
	}
	if err := s.Events().Create(ctx, e); err != nil { t.Fatalf("create event: %v", err) }
	scope := domain.EventScope{ScopeType: domain.ScopePersonal, AgentID: "agent-1", EventType: "conversation_message"}
	got, err := s.Events().GetByIdempotencyKey(ctx, "idem-1", scope)
	if err != nil { t.Fatalf("get by idempotency: %v", err) }
	if got.ID != e.ID { t.Errorf("id = %q, want %q", got.ID, e.ID) }

	// A key can be reused under a distinct AgentID namespace.
	other := *e
	other.ID = domain.ID("evt-other-agent")
	other.AgentID = "agent-2"
	if err := s.Events().Create(ctx, &other); err != nil { t.Fatalf("create other scope: %v", err) }
	otherScope := scope
	otherScope.AgentID = "agent-2"
	gotOther, err := s.Events().GetByIdempotencyKey(ctx, "idem-1", otherScope)
	if err != nil || gotOther.ID != other.ID { t.Fatalf("other scope lookup = %v, %v; want %s", gotOther, err, other.ID) }

	// The same scoped key cannot leave an orphan event row on conflict.
	duplicate := *e
	duplicate.ID = domain.ID("evt-duplicate")
	if err := s.Events().Create(ctx, &duplicate); err == nil { t.Fatal("expected duplicate key to fail") }
	if _, err := s.Events().Get(ctx, duplicate.ID); err == nil { t.Fatal("duplicate event row was not rolled back") }

	if _, err := s.Events().GetByIdempotencyKey(ctx, "missing", scope); err == nil {
		t.Error("expected ErrNotFound for missing idempotency key")
	} else if _, ok := err.(*storage.ErrNotFound); !ok { t.Errorf("expected ErrNotFound, got %T", err) }
	if _, err := s.Events().Get(ctx, domain.ID("missing-event")); err == nil { t.Error("expected ErrNotFound for missing event ID") }
}

func TestTransaction(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	err := s.Transactions().InTx(ctx, func(tx storage.Tx) error {
		m := &domain.Memory{ID: domain.ID("mem-tx"), Content: "x", Status: domain.StatusActive}
		if err := tx.Memories().Create(ctx, m); err != nil {
			return err
		}
		v := &domain.MemoryVersion{ID: domain.ID("ver-tx"), MemoryID: m.ID, VersionNo: 1, Content: "x", Status: domain.StatusActive}
		if err := tx.Versions().Create(ctx, v); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("in tx: %v", err)
	}

	if _, err := s.Memories().Get(ctx, domain.ID("mem-tx")); err != nil {
		t.Errorf("memory not persisted: %v", err)
	}
	if _, err := s.Versions().Get(ctx, domain.ID("mem-tx"), 1); err != nil {
		t.Errorf("version not persisted: %v", err)
	}

	// A failed callback must roll back writes made through transaction-bound
	// repositories, including their derived FTS updates.
	rollbackErr := fmt.Errorf("force rollback")
	err = s.Transactions().InTx(ctx, func(tx storage.Tx) error {
		m := &domain.Memory{ID: domain.ID("mem-rollback"), Content: "rollback", Status: domain.StatusActive}
		if err := tx.Memories().Create(ctx, m); err != nil {
			return err
		}
		source := &domain.Source{ID: domain.ID("source-rollback"),  SourceRef: "session/rollback"}
		if err := tx.Sources().Create(ctx, source); err != nil {
			return err
		}
		version := &domain.MemoryVersion{ID: domain.ID("version-rollback"), MemoryID: m.ID, VersionNo: 1, Content: "rollback", Status: domain.StatusActive}
		if err := tx.Versions().Create(ctx, version); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("expected rollback error %v, got %v", rollbackErr, err)
	}
	if _, err := s.Memories().Get(ctx, domain.ID("mem-rollback")); err == nil {
		t.Fatal("memory written in rolled-back transaction is visible")
	}
	if _, err := s.Sources().Get(ctx, domain.ID("source-rollback")); err == nil {
		t.Fatal("source written in rolled-back transaction is visible")
	}
	if _, err := s.Versions().Get(ctx, domain.ID("mem-rollback"), 1); err == nil {
		t.Fatal("version written in rolled-back transaction is visible")
	}

	// Event and job writes must share the same transaction so a failed enqueue
	// cannot leave an event that has no corresponding work item.
	now := time.Now().UTC()
	err = s.Transactions().InTx(ctx, func(tx storage.Tx) error {
		e := &domain.Event{ID: domain.ID("evt-rollback"), AgentID: "agent", IdempotencyKey: "idem-rollback", OccurredAt: now, ReceivedAt: now, ProcessingStatus: "pending"}
		if err := tx.Events().Create(ctx, e); err != nil { return err }
		j := &domain.Job{ID: domain.ID("job-rollback"), JobType: "formation", Status: domain.JobPending, Payload: map[string]any{"event_id": e.ID.String()}, AvailableAt: now}
		if err := tx.Jobs().Create(ctx, j); err != nil { return err }
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) { t.Fatalf("expected event/job rollback error, got %v", err) }
	if _, err := s.Events().Get(ctx, domain.ID("evt-rollback")); err == nil {
		t.Fatal("event written in rolled-back transaction is visible")
	}
	if _, err := s.Events().GetByIdempotencyKey(ctx, "idem-rollback", domain.EventScope{ScopeType: domain.ScopePersonal, AgentID: "agent"}); err == nil {
		t.Fatal("idempotency registration from rolled-back transaction is visible")
	}
	if _, err := s.Jobs().Get(ctx, domain.ID("job-rollback")); err == nil {
		t.Fatal("job written in rolled-back transaction is visible")
	}
}
