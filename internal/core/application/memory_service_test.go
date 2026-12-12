package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func newTestService(t *testing.T) (*application.MemoryService, *sqlitecore.Store) {
	t.Helper()
	store, err := sqlitecore.Open(context.Background(), filepath.Join(t.TempDir(), "core.db"))
	if err != nil { t.Fatalf("open Core store: %v", err) }
	t.Cleanup(func() { _ = store.Close() })
	var next atomic.Uint64
	generate := func() (string, error) { return fmt.Sprintf("generated-%d", next.Add(1)), nil }
	return application.NewMemoryService(store, generate), store
}

func projectMemoryInput(key, content string) application.CreateMemoryInput {
	return application.CreateMemoryInput{
		Type: "project_fact", Content: content,
		Scope: domain.Scope{Type: domain.ScopeProject, ID: "project-hippora"},
		Importance: 0.8, Confidence: 0.95,
		Tags: []string{"architecture"}, Entities: []string{"HipporaMem"},
		Metadata: map[string]string{"origin":"test"}, SourceRef:"agent/session/1#event-1",
		IdempotencyKey: key,
	}
}

func TestCreateIsTransactionalAndIdempotent(t *testing.T) {
	service, store := newTestService(t)
	ctx := context.Background()
	input := projectMemoryInput("adapter/session/event-1", "HipporaMem uses a Core Memory model")

	first, err := service.Create(ctx, input)
	if err != nil { t.Fatalf("create memory: %v", err) }
	if first.Duplicate { t.Fatal("first create must not be marked duplicate") }
	if first.Memory.Status != domain.MemoryActive { t.Fatalf("status = %q, want active", first.Memory.Status) }

	replay, err := service.Create(ctx, input)
	if err != nil { t.Fatalf("replay create: %v", err) }
	if !replay.Duplicate { t.Fatal("replay should be marked duplicate") }
	if replay.Memory.ID != first.Memory.ID { t.Fatalf("replay memory ID = %q, want %q", replay.Memory.ID, first.Memory.ID) }

	loaded, err := service.Get(ctx, first.Memory.ID)
	if err != nil { t.Fatal(err) }
	if loaded.Content != input.Content { t.Fatalf("loaded content = %q, want %q", loaded.Content, input.Content) }
	if _, err := store.FindOperationByIdempotencyKey(ctx, input.IdempotencyKey); err != nil {
		t.Fatalf("operation ledger entry missing: %v", err)
	}
}

func TestIdempotencyKeyCannotBeReusedForDifferentCreateInput(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	input := projectMemoryInput("adapter/session/event-2", "original fact")
	if _, err := service.Create(ctx, input); err != nil { t.Fatal(err) }

	changed := input
	changed.Content = "different fact"
	if _, err := service.Create(ctx, changed); !errors.Is(err, ports.ErrIdempotencyConflict) {
		t.Fatalf("key reuse error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestUpdateAndLifecycleTransitions(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	created, err := service.Create(ctx, projectMemoryInput("create/event-3", "initial content"))
	if err != nil { t.Fatal(err) }

	updatedContent := "refined content"
	update := application.UpdateMemoryInput{Content: &updatedContent, IdempotencyKey:"update/event-3"}
	updated, err := service.Update(ctx, created.Memory.ID, update)
	if err != nil { t.Fatalf("update memory: %v", err) }
	if updated.Memory.Content != updatedContent { t.Fatalf("updated content = %q", updated.Memory.Content) }

	replayUpdate, err := service.Update(ctx, created.Memory.ID, update)
	if err != nil { t.Fatalf("replay update: %v", err) }
	if !replayUpdate.Duplicate { t.Fatal("replayed update should be marked duplicate") }

	archived, err := service.Archive(ctx, created.Memory.ID, "archive/event-3")
	if err != nil { t.Fatal(err) }
	if archived.Memory.Status != domain.MemoryArchived { t.Fatalf("status = %q, want archived", archived.Memory.Status) }
	archivedReplay, err := service.Archive(ctx, created.Memory.ID, "archive/event-3")
	if err != nil || !archivedReplay.Duplicate { t.Fatalf("archive replay = %+v, %v", archivedReplay, err) }

	restored, err := service.Restore(ctx, created.Memory.ID, "restore/event-3")
	if err != nil { t.Fatal(err) }
	if restored.Memory.Status != domain.MemoryActive { t.Fatalf("status = %q, want active", restored.Memory.Status) }

	deleted, err := service.Delete(ctx, created.Memory.ID, "delete/event-3")
	if err != nil { t.Fatal(err) }
	if deleted.Memory.Status != domain.MemoryDeleted || deleted.Memory.DeletedAt == nil {
		t.Fatalf("soft delete result is incomplete: %+v", deleted.Memory)
	}
	if _, err := service.Get(ctx, created.Memory.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Get deleted memory error = %v, want ErrNotFound", err)
	}
	deleteReplay, err := service.Delete(ctx, created.Memory.ID, "delete/event-3")
	if err != nil { t.Fatalf("replay delete: %v", err) }
	if !deleteReplay.Duplicate { t.Fatal("replayed delete should be marked duplicate") }
	if deleteReplay.Memory.Content != "" || deleteReplay.Memory.Metadata != nil || deleteReplay.Memory.Tags != nil {
		t.Fatalf("deleted replay must return a content-free tombstone: %+v", deleteReplay.Memory)
	}
	if _, err := service.Restore(ctx, created.Memory.ID, "invalid-restore/event-3"); err == nil {
		t.Fatal("deleted memory must not be restorable")
	}
}

func TestInvalidUpdateDoesNotPartiallyModifyMemory(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	created, err := service.Create(ctx, projectMemoryInput("create/event-4", "stable content"))
	if err != nil { t.Fatal(err) }
	invalidImportance := 1.5
	_, err = service.Update(ctx, created.Memory.ID, application.UpdateMemoryInput{
		Importance:&invalidImportance, IdempotencyKey:"update/invalid-importance",
	})
	if err == nil { t.Fatal("invalid importance should be rejected") }
	loaded, err := service.Get(ctx, created.Memory.ID)
	if err != nil { t.Fatal(err) }
	if loaded.Importance != 0.8 || loaded.Content != "stable content" {
		t.Fatalf("invalid update partially changed memory: %+v", loaded)
	}
}

func TestOperationFailureRollsBackMemoryCreation(t *testing.T) {
	store, err := sqlitecore.Open(context.Background(), filepath.Join(t.TempDir(), "rollback.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	calls := 0
	generate := func() (string, error) {
		calls++
		if calls == 1 { return "memory-created-before-op", nil }
		return "", errors.New("simulated operation ID failure")
	}
	service := application.NewMemoryService(store, generate)
	_, err = service.Create(context.Background(), projectMemoryInput("rollback/event", "must roll back"))
	if err == nil { t.Fatal("expected operation ID generation failure") }
	if _, err := store.GetMemory(context.Background(), "memory-created-before-op"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("memory should have rolled back, got %v", err)
	}
}
