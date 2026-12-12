package sqlitecore

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"os"
	"runtime"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "core.db"))
	if err != nil { t.Fatalf("open Core SQLite: %v", err) }
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func memory(id, content string) domain.Memory {
	return domain.Memory{
		ID: domain.MemoryID(id), Type: "fact", Content: content,
		Scope: domain.Scope{Type: domain.ScopePersonal},
		Importance: 0.8, Confidence: 0.9, Status: domain.MemoryActive,
	}
}

func TestOpenCreatesCoreSchemaAndMigrationsAreIdempotent(t *testing.T) {
	store := openTestStore(t)
	if err := store.Migrate(context.Background()); err != nil { t.Fatalf("second migration pass: %v", err) }
	for _, table := range []string{"memories", "memory_relations", "memory_operations", "memory_fts", "core_schema_migrations"} {
		exists, err := hasTable(context.Background(), store.db, table)
		if err != nil { t.Fatalf("inspect %s: %v", table, err) }
		if !exists { t.Errorf("expected Core table %q", table) }
	}
	var mode string
	if err := store.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil { t.Fatalf("read journal mode: %v", err) }
	if mode != "wal" { t.Fatalf("journal mode = %q, want wal", mode) }
	var version int
	if err := store.db.QueryRow("SELECT MAX(version) FROM core_schema_migrations").Scan(&version); err != nil { t.Fatal(err) }
	if version != schemaVersion { t.Fatalf("Core schema version = %d, want %d", version, schemaVersion) }
}


func TestDatabaseFilePermissionsArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("POSIX file permissions are not supported on Windows") }
	path := filepath.Join(t.TempDir(), "private.db")
	store, err := Open(context.Background(), path)
	if err != nil { t.Fatalf("open Core SQLite: %v", err) }
	defer store.Close()
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("database file permissions = %04o, want 0600", got)
	}
}


func TestInMemoryStoresAreIsolated(t *testing.T) {
	first, err := Open(context.Background(), ":memory:")
	if err != nil { t.Fatalf("open first in-memory Core store: %v", err) }
	defer first.Close()
	second, err := Open(context.Background(), ":memory:")
	if err != nil { t.Fatalf("open second in-memory Core store: %v", err) }
	defer second.Close()

	if err := first.CreateMemory(context.Background(), memory("first-only", "private first database")); err != nil {
		t.Fatalf("write first in-memory store: %v", err)
	}
	if _, err := second.GetMemory(context.Background(), "first-only"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("second in-memory store should not share first store data, got %v", err)
	}
}

func TestOpenRejectsPrototypeDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prototype.db")
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY)`); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`CREATE TABLE events(id TEXT PRIMARY KEY)`); err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }

	_, err = Open(context.Background(), path)
	if err == nil { t.Fatal("expected incompatible prototype database to be rejected") }
	if !contains(err.Error(), "fresh database path") { t.Fatalf("unexpected error: %v", err) }
}

func TestCoreTransactionRollsBackMemoryRelationAndOperation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if err := store.CreateMemory(ctx, memory("m1", "first")); err != nil { t.Fatal(err) }
	if err := store.CreateMemory(ctx, memory("m2", "second")); err != nil { t.Fatal(err) }
	rollback := errors.New("force rollback")

	err := store.WithinTransaction(ctx, func(tx ports.Transaction) error {
		if err := tx.Memories().CreateMemory(ctx, memory("m3", "third")); err != nil { return err }
		if err := tx.Relations().CreateRelation(ctx, domain.MemoryRelation{
			ID:"r1", From:"m1", To:"m3", Type:domain.RelationRelatedTo, Weight:0.5,
		}); err != nil { return err }
		if err := tx.Operations().AppendOperation(ctx, domain.MemoryOperation{
			ID:"op1", Type:domain.OperationMemoryCreated, TargetMemoryID:"m3",
			ResultObjectID:"m3", IdempotencyKey:"adapter/session/event-3", Fingerprint:"fp-m3", Status:domain.OperationApplied, Summary:"created m3",
		}); err != nil { return err }
		return rollback
	})
	if !errors.Is(err, rollback) { t.Fatalf("transaction error = %v, want rollback sentinel", err) }
	if _, err := store.GetMemory(ctx, "m3"); !errors.Is(err, ports.ErrNotFound) { t.Fatalf("m3 should be rolled back, got %v", err) }
	relations, err := store.ListRelationsFrom(ctx, "m1", 10)
	if err != nil { t.Fatal(err) }
	if len(relations) != 0 { t.Fatalf("relations after rollback = %d, want 0", len(relations)) }
	if _, err := store.FindOperationByIdempotencyKey(ctx, "adapter/session/event-3"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("operation should be rolled back, got %v", err)
	}
}

func TestOperationAppendIsIdempotentAndDetectsKeyReuse(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	first := domain.MemoryOperation{
		ID:"op-1", Type:domain.OperationMemoryCreated, TargetMemoryID:"memory-1",
		ResultObjectID:"memory-1", IdempotencyKey:"source/event-1", Fingerprint:"fp-create-memory", Status:domain.OperationApplied, Summary:"created memory",
	}
	if err := store.AppendOperation(ctx, first); err != nil { t.Fatal(err) }
	replay := first
	replay.ID = "op-retry"
	if err := store.AppendOperation(ctx, replay); err != nil { t.Fatalf("same logical operation should be idempotent: %v", err) }
	stored, err := store.FindOperationByIdempotencyKey(ctx, first.IdempotencyKey)
	if err != nil { t.Fatal(err) }
	if stored.ID != first.ID { t.Fatalf("stored operation ID = %q, want original %q", stored.ID, first.ID) }

	conflict := replay
	conflict.Fingerprint = "sha256:different-payload"
	if err := store.AppendOperation(ctx, conflict); !errors.Is(err, ports.ErrIdempotencyConflict) {
		t.Fatalf("key reuse error = %v, want ErrIdempotencyConflict", err)
	}
}

func contains(value, fragment string) bool {
	return len(fragment) == 0 || (len(value) >= len(fragment) && index(value, fragment) >= 0)
}

func index(value, fragment string) int {
	for i := 0; i+len(fragment) <= len(value); i++ {
		if value[i:i+len(fragment)] == fragment { return i }
	}
	return -1
}
