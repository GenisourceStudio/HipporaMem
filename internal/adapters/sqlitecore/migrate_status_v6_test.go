package sqlitecore

import (
	"context"
	"path/filepath"
	"testing"
)

// TestMigrationV6WidensStatusConstraint verifies that a fresh Core database
// accepts the extended lifecycle statuses and that the FTS trigger still
// fires after the table rebuild.
func TestMigrationV6WidensStatusConstraint(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "v6.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// The memories status CHECK must accept the new lifecycle statuses.
	for _, status := range []string{"candidate", "pending_review", "superseded", "expired"} {
		if _, err := store.db.ExecContext(ctx,
			"INSERT INTO memories(id,memory_type,content,scope_type,importance,confidence,status,created_at,updated_at) VALUES(?,?,?,?,0.5,0.5,?,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')",
			"m-"+status, "fact", "status "+status, "personal", status); err != nil {
			t.Fatalf("status %q rejected by memories CHECK: %v", status, err)
		}
	}
	// FTS trigger fires for candidate too (status <> deleted).
	var n int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memory_fts WHERE memory_id = ?", "m-candidate").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("FTS trigger did not fire for candidate: count=%d", n)
	}
	// Indexes survive the rebuild.
	var idx int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name IN ('idx_memories_scope','idx_memories_updated')").Scan(&idx); err != nil {
		t.Fatal(err)
	}
	if idx != 2 {
		t.Fatalf("indexes missing after rebuild: %d", idx)
	}
}
