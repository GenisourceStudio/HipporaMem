package worker_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/extensions/dreaming"
)

func openStore(t *testing.T) (*sqlitecore.Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	st, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, ctx
}

func TestWorkerRunOncePromotesCandidateViaLifecycle(t *testing.T) {
	st, ctx := openStore(t)
	m := domain.Memory{ID: "cand-1", Type: "fact", Content: "a candidate fact", Scope: domain.Scope{Type: domain.ScopePersonal},
		Importance: .5, Confidence: .5, Status: domain.MemoryStatusCandidate, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := st.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}

	env := worker.Env{Store: st, Cursor: st, Memories: coreapp.NewMemoryService(st, nil), Dreaming: dreaming.NewStore()}
	w := worker.New(worker.Config{BatchSize: 10}, env, []worker.Task{&worker.LifecycleTask{}}, nil)
	out, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected lifecycle outcome")
	}
	got, err := st.GetMemory(ctx, "cand-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.MemoryActive {
		t.Fatalf("status = %q, want active", got.Status)
	}
	// cursor persisted and a second tick is a no-op
	cur, err := st.GetWorkerCursor(ctx, "task:lifecycle")
	if err != nil || cur == "" {
		t.Fatalf("cursor = %q err=%v", cur, err)
	}
	out2, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out2) != 0 {
		t.Fatalf("second tick should have no outcomes: %+v", out2)
	}
}

func TestWorkerDedupTaskCreatesDreamingProposal(t *testing.T) {
	st, ctx := openStore(t)
	now := time.Now().UTC()
	for _, m := range []domain.Memory{
		{ID: "d1", Type: "fact", Content: "The project uses SQLite as its database", Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now},
		{ID: "d2", Type: "fact", Content: "The project uses SQLite as its database", Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .5, Confidence: .8, Status: domain.MemoryActive, CreatedAt: now, UpdatedAt: now},
	} {
		if err := st.CreateMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	ds := dreaming.NewStore()
	env := worker.Env{Store: st, Cursor: st, Dreaming: ds, Memories: coreapp.NewMemoryService(st, nil)}
	w := worker.New(worker.Config{BatchSize: 10}, env, []worker.Task{&worker.DedupTask{}}, nil)
	out, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected dedup proposal outcome")
	}
	props, _ := ds.List(ctx, dreaming.StatusProposed)
	if len(props) == 0 {
		t.Fatal("expected a dreaming proposal")
	}
}

// TestWorkerScansNewMemoryWithLowerID: the old lexicographic id cursor missed
// new random hex ids smaller than the last scanned id; the (updated_at,id)
// keyset must pick them up.
func TestWorkerScansNewMemoryWithLowerID(t *testing.T) {
	st, ctx := openStore(t)
	now := time.Now().UTC()
	seed := domain.Memory{ID: "fffe0001", Type: "fact", Content: "existing active memory", Scope: domain.Scope{Type: domain.ScopePersonal},
		Importance: .5, Confidence: .5, Status: domain.MemoryActive, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)}
	if err := st.CreateMemory(ctx, seed); err != nil {
		t.Fatal(err)
	}
	env := worker.Env{Store: st, Cursor: st, Memories: coreapp.NewMemoryService(st, nil), Dreaming: dreaming.NewStore()}
	w := worker.New(worker.Config{BatchSize: 10}, env, []worker.Task{&worker.LifecycleTask{}}, nil)
	if _, err := w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	} // cursor now at fffe0001

	// New memory: lowercase hex id sorts BELOW the cursor, but updated later.
	newer := domain.Memory{ID: "0000abcd", Type: "fact", Content: "new candidate fact", Scope: domain.Scope{Type: domain.ScopePersonal},
		Importance: .5, Confidence: .5, Status: domain.MemoryStatusCandidate, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateMemory(ctx, newer); err != nil {
		t.Fatal(err)
	}
	out, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("worker did not pick up the new lower-id memory after cursor")
	}
	got, err := st.GetMemory(ctx, "0000abcd")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.MemoryActive {
		t.Fatalf("status = %q, want active", got.Status)
	}
}
