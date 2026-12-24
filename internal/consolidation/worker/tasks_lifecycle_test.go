package worker_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/extensions/dreaming"
)

func TestExpireTaskExpiresPastValidUntil(t *testing.T) {
	st, ctx := openStore(t)
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	mk := func(id string, until *time.Time) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: "fact " + id, Scope: domain.Scope{Type: domain.ScopePersonal},
			Importance: .5, Confidence: .5, Status: domain.MemoryActive, ValidUntil: until, CreatedAt: now, UpdatedAt: now}
	}
	if err := st.CreateMemory(ctx, mk("exp-1", &past)); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateMemory(ctx, mk("keep-1", &future)); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateMemory(ctx, mk("keep-2", nil)); err != nil {
		t.Fatal(err)
	}

	env := worker.Env{Store: st, Cursor: st, Memories: coreapp.NewMemoryService(st, nil), Dreaming: dreaming.NewStore()}
	w := worker.New(worker.Config{BatchSize: 10}, env, nil, []worker.GlobalTask{&worker.ExpireTask{Now: func() time.Time { return now }}})
	out, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("outcomes = %+v, want 1", out)
	}
	got, _ := st.GetMemory(ctx, "exp-1")
	if got.Status != domain.MemoryStatusExpired {
		t.Fatalf("status = %q, want expired", got.Status)
	}
	keep, _ := st.GetMemory(ctx, "keep-1")
	if keep.Status != domain.MemoryActive {
		t.Fatalf("keep-1 status = %q, want active", keep.Status)
	}
}

func TestDecayTaskLowersAgingImportanceButNotBelowFloor(t *testing.T) {
	st, ctx := openStore(t)
	now := time.Now().UTC()
	old := now.Add(-90 * 24 * time.Hour)
	mk := func(id string, imp float64) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: "decay fact " + id, Scope: domain.Scope{Type: domain.ScopePersonal},
			Importance: imp, Confidence: .8, Status: domain.MemoryActive, CreatedAt: old, UpdatedAt: old}
	}
	if err := st.CreateMemory(ctx, mk("dec-1", 0.8)); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateMemory(ctx, mk("dec-floor", 0.06)); err != nil {
		t.Fatal(err)
	}
	env := worker.Env{Store: st, Cursor: st, Memories: coreapp.NewMemoryService(st, nil), Dreaming: dreaming.NewStore()}
	w := worker.New(worker.Config{BatchSize: 10}, env, nil, []worker.GlobalTask{&worker.DecayTask{HalfLifeDays: 30, MinImportance: 0.05, GraceDays: 7, Now: func() time.Time { return now }}})
	out, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected decay outcomes")
	}
	got, _ := st.GetMemory(ctx, "dec-1")
	if got.Importance >= 0.8 {
		t.Fatalf("importance not decayed: %v", got.Importance)
	}
	if got.Importance < 0.05 {
		t.Fatalf("importance dropped below floor: %v", got.Importance)
	}
	floor, _ := st.GetMemory(ctx, "dec-floor")
	if floor.Importance < 0.05 {
		t.Fatalf("floor violated: %v", floor.Importance)
	}
}

func TestConflictTaskUsesEvidenceSource(t *testing.T) {
	st, ctx := openStore(t)
	now := time.Now().UTC()
	mk := func(id, content string) domain.Memory {
		return domain.Memory{ID: domain.MemoryID(id), Type: "user_preference", Content: content,
			Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: .5, Confidence: .8, Status: domain.MemoryActive,
			SourceRef: "agent://pi/session/s#" + id, CreatedAt: now, UpdatedAt: now}
	}
	memA := mk("cf-1", "Alice prefers tea")
	memB := mk("cf-2", "Alice prefers coffee")
	if err := st.CreateMemory(ctx, memA); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateMemory(ctx, memB); err != nil {
		t.Fatal(err)
	}

	ds := dreaming.NewStore()
	env := worker.Env{Store: st, Cursor: st, Dreaming: ds, Memories: coreapp.NewMemoryService(st, nil), Evidence: worker.SourceRefEvidence{}}
	w := worker.New(worker.Config{BatchSize: 10}, env, []worker.Task{&worker.ConflictTask{}}, nil)
	out, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected conflict proposal outcomes")
	}
	props, _ := ds.List(ctx, dreaming.StatusProposed)
	found := false
	for _, p := range props {
		if len(p.TargetIDs) == 2 && strings.Contains(p.Rationale, "conflict") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a two-sided conflict proposal, got %+v", props)
	}
}

func TestSourceRefEvidenceBuildsSupportingRecords(t *testing.T) {
	ms := []domain.Memory{{ID: "m1", Content: "hello world", Confidence: .8, SourceRef: "agent://pi/session/s#1"}}
	recs, err := worker.SourceRefEvidence{}.RecordsFor(context.Background(), ms)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("records = %d", len(recs))
	}
	if recs[0].Role != "supports" || recs[0].MemoryID != "m1" || recs[0].SourceRef != "agent://pi/session/s#1" {
		t.Fatalf("bad record: %+v", recs[0])
	}
}

func TestPerTaskCursorsIsolateTasks(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "pt.db")
	st, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := domain.Memory{ID: "x", Type: "fact", Content: "per task cursor", Scope: domain.Scope{Type: domain.ScopePersonal},
		Importance: .5, Confidence: .5, Status: domain.MemoryActive, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := st.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	env := worker.Env{Store: st, Cursor: st, Memories: coreapp.NewMemoryService(st, nil), Dreaming: dreaming.NewStore()}
	w := worker.New(worker.Config{BatchSize: 10}, env, []worker.Task{&worker.LifecycleTask{}, &worker.DedupTask{}}, nil)
	if _, err := w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"task:lifecycle", "task:dedup"} {
		if v, err := st.GetWorkerCursor(ctx, name); err != nil || v == "" {
			t.Fatalf("cursor %q = %q err=%v", name, v, err)
		}
	}
}
