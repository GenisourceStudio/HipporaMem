package memoryintel

import (
	"context"
	"strings"
	"testing"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions/versioning"
)

func testSnapshot(id string, version int, content string) versioning.Snapshot {
	return versioning.Snapshot{
		ID: id, MemoryID: domain.MemoryID("history-memory"), Version: version,
		Type: TypeProjectFact, Content: content, Importance: 0.5, Confidence: 0.7,
		Tags: []string{"db"}, Entities: []string{"SQLite"},
		Metadata:   map[string]string{"origin": "test"},
		SourceRef:  "session/1",
		RecordedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func seededHistory(t *testing.T) (*versioning.Store, *HistoryReader) {
	t.Helper()
	ctx := context.Background()
	store := versioning.NewStore()
	for _, s := range []versioning.Snapshot{
		testSnapshot("h:v1", 1, "original content"),
		testSnapshot("h:v2", 2, "revised content"),
		testSnapshot("h:v3", 3, "current content"),
	} {
		if err := store.Append(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	reader, err := NewHistoryReader(store)
	if err != nil {
		t.Fatal(err)
	}
	return store, reader
}

func TestHistoryReaderReadsOrderedHistoryWithDefensiveCopies(t *testing.T) {
	_, reader := seededHistory(t)
	ctx := context.Background()
	id := domain.MemoryID("history-memory")

	history, err := reader.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[0].Version != 1 || history[2].Version != 3 {
		t.Fatalf("unexpected history: %+v", history)
	}
	if history[0].Content != "original content" || history[2].Content != "current content" {
		t.Fatalf("history order wrong: %+v", history)
	}

	history[0].Content = "mutated"
	history[0].Tags[0] = "mutated"
	history[0].Metadata["origin"] = "mutated"
	again, err := reader.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if again[0].Content != "original content" || again[0].Tags[0] != "db" || again[0].Metadata["origin"] != "test" {
		t.Fatalf("reader leaked mutable state: %+v", again[0])
	}
}

func TestHistoryReaderBeforeAfter(t *testing.T) {
	_, reader := seededHistory(t)
	ctx := context.Background()
	id := domain.MemoryID("history-memory")

	ba, found, err := reader.BeforeAfter(ctx, id, 2)
	if err != nil || !found {
		t.Fatalf("version 2 not found: %v, %v", ba, err)
	}
	if ba.Before == nil || ba.Before.Version != 1 || ba.Before.Content != "original content" {
		t.Fatalf("wrong before snapshot: %+v", ba.Before)
	}
	if ba.After.Version != 2 || ba.After.Content != "revised content" {
		t.Fatalf("wrong after snapshot: %+v", ba.After)
	}

	first, found, err := reader.BeforeAfter(ctx, id, 1)
	if err != nil || !found || first.Before != nil {
		t.Fatalf("first version has no predecessor: %+v, %v, %v", first, found, err)
	}
	if _, found, err := reader.BeforeAfter(ctx, id, 99); err != nil || found {
		t.Fatalf("unknown version must not be found: %v, %v", found, err)
	}
}

func TestHistoryReaderRollbackPlanIsAppendOnly(t *testing.T) {
	store, reader := seededHistory(t)
	ctx := context.Background()
	id := domain.MemoryID("history-memory")

	plan, err := reader.RollbackPlan(ctx, id, 1, "bad migration")
	if err != nil {
		t.Fatal(err)
	}
	if plan.RestoresVersion != 1 || plan.Snapshot.Version != 4 {
		t.Fatalf("rollback plan version wrong: %+v", plan)
	}
	if plan.Snapshot.Content != "original content" {
		t.Fatalf("rollback must restore target content: %+v", plan.Snapshot)
	}
	if !strings.Contains(plan.Snapshot.ChangeNote, "rollback to v1") || !strings.Contains(plan.Snapshot.ChangeNote, "bad migration") {
		t.Fatalf("rollback note missing: %q", plan.Snapshot.ChangeNote)
	}
	if plan.Snapshot.ID == "h:v1" {
		t.Fatal("rollback must not reuse a snapshot ID")
	}

	// Producing the plan must not mutate the extension store or Core tables.
	before, err := store.History(ctx, id)
	if err != nil || len(before) != 3 {
		t.Fatalf("plan mutated history: %d, %v", len(before), err)
	}
	if err := store.Append(ctx, plan.Snapshot); err != nil {
		t.Fatal(err)
	}
	after, err := store.History(ctx, id)
	if err != nil || len(after) != 4 || after[3].Content != "original content" {
		t.Fatalf("explicit append did not restore version: %+v, %v", after, err)
	}

	if _, err := reader.RollbackPlan(ctx, id, 99, "x"); err == nil {
		t.Fatal("unknown rollback version must be rejected")
	}
}

func TestDiffSnapshotsLabelsWithoutRawContent(t *testing.T) {
	before := testSnapshot("h:v1", 1, "secret raw content")
	after := testSnapshot("h:v2", 2, "different raw content")
	after.Confidence = 0.9
	d := DiffSnapshots(before, after)
	if d.FromVersion != 1 || d.ToVersion != 2 {
		t.Fatalf("diff versions wrong: %+v", d)
	}
	joined := strings.Join(d.Changes, ",")
	for _, want := range []string{"content_changed", "confidence_changed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %v", want, d.Changes)
		}
	}
	if strings.Contains(joined, "secret raw content") || strings.Contains(joined, "different raw content") {
		t.Fatalf("diff must not echo raw content: %v", d.Changes)
	}
}

func TestHistoryReaderRequiresSource(t *testing.T) {
	if _, err := NewHistoryReader(nil); err == nil {
		t.Fatal("nil snapshot source must be rejected")
	}
	var reader HistoryReader
	if _, err := reader.Read(context.Background(), "any"); err == nil {
		t.Fatal("zero-value reader must reject reads")
	}
}
