package coreruntime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"hippora/internal/consolidation/worker"
)

// TestBackgroundWorkerOptionWiresAnInProcessWorker verifies that a Runtime
// opened with BackgroundWorker enabled exposes a worker whose RunOnce works.
func TestBackgroundWorkerOptionWiresAnInProcessWorker(t *testing.T) {
	ctx := context.Background()
	rt, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "bw.db"), Options{
		BackgroundWorker: BackgroundWorkerOptions{Enabled: true, Interval: 0, BatchSize: 10,
			Tasks: worker.TaskConfig{Lifecycle: true, Index: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Worker() == nil {
		t.Fatal("expected an in-process worker to be wired")
	}
	if _, err := rt.Worker().RunOnce(ctx); err != nil {
		t.Fatalf("worker tick: %v", err)
	}
}

func TestBackgroundWorkerDisabledByDefault(t *testing.T) {
	ctx := context.Background()
	rt, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "bw-off.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Worker() != nil {
		t.Fatal("worker must be nil by default")
	}
}

// TestConsolidationTaskWiredWhenConfigured verifies that enabling the
// consolidation task with LLM config actually registers the task and the
// worker's Env.Consolidation service (regression: the toggle was once ignored).
func TestConsolidationTaskWiredWhenConfigured(t *testing.T) {
	ctx := context.Background()
	// A minimal mock LLM gateway that returns an empty "noop" adjudication.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"{\"action\":\"noop\",\"confidence\":0.9}"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()

	dbPath := filepath.Join(t.TempDir(), "bw-consol.db")
	rt, err := OpenWithOptions(ctx, dbPath, Options{
		BackgroundWorker: BackgroundWorkerOptions{
			Enabled: true, Interval: 0, BatchSize: 10,
			Tasks: worker.TaskConfig{Consolidation: true, Lifecycle: true},
			Consolidation: &ConsolidationWorkerConfig{
				LLMBaseURL: srv.URL, LLMModel: "mock", MaxTokens: 256,
				MatchLimit: 5, MinConfidence: 0.7, RequireApproval: true,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Worker() == nil {
		t.Fatal("expected in-process worker")
	}
	w := rt.Worker()
	if !w.HasTask("consolidation") {
		t.Fatal("consolidation task was not registered despite config")
	}
}

// TestConsolidationTaskSkippedWithoutLLM verifies that enabling the toggle
// without LLM config does not register a broken task.
func TestConsolidationTaskSkippedWithoutLLM(t *testing.T) {
	ctx := context.Background()
	rt, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "bw-consol-off.db"), Options{
		BackgroundWorker: BackgroundWorkerOptions{
			Enabled: true, Interval: 0, BatchSize: 10,
			Tasks: worker.TaskConfig{Consolidation: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Worker() == nil {
		t.Fatal("expected in-process worker")
	}
	if rt.Worker().HasTask("consolidation") {
		t.Fatal("consolidation task must not be registered without LLM config")
	}
}
