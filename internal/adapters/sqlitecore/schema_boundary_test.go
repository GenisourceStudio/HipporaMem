package sqlitecore

import (
	"context"
	"testing"
)

func TestCoreSchemaDoesNotOwnSessionOrExtensionTables(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	forbidden := []string{
		"events", "event_idempotency_keys", "jobs", "memory_versions", "sources",
		"entities", "summaries", "summary_pending", "notes", "wiki_pages",
		"memory_evidence", "evidence_links", "dreaming_runs", "dreaming_candidates",
	}
	for _, name := range forbidden {
		exists, err := hasTable(ctx, store.db, name)
		if err != nil { t.Fatalf("inspect forbidden table %q: %v", name, err) }
		if exists { t.Errorf("Core schema must not own table %q", name) }
	}
	for _, name := range []string{"memories", "memory_relations", "memory_operations", "memory_fts", "core_schema_migrations"} {
		exists, err := hasTable(ctx, store.db, name)
		if err != nil { t.Fatalf("inspect Core table %q: %v", name, err) }
		if !exists { t.Errorf("Core schema is missing table %q", name) }
	}
}
