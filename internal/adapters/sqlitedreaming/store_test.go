package sqlitedreaming_test

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	"hippora/internal/extensions/dreaming"
)

func TestSQLiteDreamingStoreProposeListTransition(t *testing.T) {
	ctx := context.Background()
	core, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "dream.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	store := sqlitedreaming.Open(core.SQLHandle())
	p := dreaming.Proposal{ID: "p1", ScopeID: "personal", Kind: "merge", TargetIDs: []string{"a", "b"}, Rationale: "possible duplicate"}
	if err := store.Propose(ctx, p); err != nil {
		t.Fatal(err)
	}
	ps, err := store.List(ctx, dreaming.StatusProposed)
	if err != nil || len(ps) != 1 {
		t.Fatalf("list: %v %d", err, len(ps))
	}
	if err := store.Transition(ctx, "p1", dreaming.StatusApproved, "reviewer", "ok"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get(ctx, "p1")
	if err != nil || !ok || got.Status != dreaming.StatusApproved {
		t.Fatalf("get: %+v %v %v", got, ok, err)
	}
	if err := store.Transition(ctx, "p1", dreaming.StatusProposed, "reviewer", "bad"); err == nil {
		t.Fatal("expected illegal transition error")
	}
	evs, err := store.Events(ctx, "p1")
	if err != nil || len(evs) != 1 {
		t.Fatalf("events %v %d", err, len(evs))
	}
}
