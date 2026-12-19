package worker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// Config configures the Worker loop.
type Config struct {
	Interval  time.Duration // ticker interval for Start
	BatchSize int           // memories per scan page
	Tasks     TaskConfig
}

func (c Config) normalized() Config {
	if c.Interval <= 0 {
		c.Interval = time.Minute
	}
	if c.BatchSize <= 0 {
		c.BatchSize = 100
	}
	return c
}

// Worker runs the background tasks in a single loop with one persisted cursor.
type Worker struct {
	cfg         Config
	env         Env
	tasks       []Task
	globalTasks []GlobalTask
	lowFreq     []GlobalTask
	tick        int
}

// New creates a Worker. tasks and globalTasks are optional.
func New(cfg Config, env Env, tasks []Task, globalTasks []GlobalTask) *Worker {
	return &Worker{cfg: cfg.normalized(), env: env, tasks: tasks, globalTasks: globalTasks}
}

// WithLowFrequencyTasks registers tasks that run every N ticks (e.g. reinforcement).
func (w *Worker) WithLowFrequencyTasks(tasks ...GlobalTask) *Worker {
	w.lowFreq = append(w.lowFreq, tasks...)
	return w
}

// RunOnce executes one full tick: scan Memories after the cursor, run each
// Task on them, run global tasks, then persist the advanced cursor (only
// after the per-item outcomes succeeded, so a crash re-scans the same page).
func (w *Worker) RunOnce(ctx context.Context) ([]Outcome, error) {
	if w == nil || w.env.Store == nil {
		return nil, errors.New("background worker is not configured")
	}
	if w.env.Cursor == nil {
		return nil, errors.New("background worker cursor store is not configured")
	}
	cursorName := "background"
	after := domain.MemoryID("")
	if v, err := w.env.Cursor.GetWorkerCursor(ctx, cursorName); err == nil {
		after = domain.MemoryID(v)
	} else {
		return nil, err
	}

	outcomes := make([]Outcome, 0)
	var lastID domain.MemoryID = after
	for {
		page, err := w.scan(ctx, after, w.cfg.BatchSize)
		if err != nil {
			return outcomes, fmt.Errorf("scan memories: %w", err)
		}
		if len(page) == 0 {
			break
		}
		for i := range page {
			m := page[i]
			for _, task := range w.tasks {
				outs, err := task.ProcessNew(ctx, m, w.env)
				if err != nil {
					return outcomes, fmt.Errorf("task %s on memory %s: %w", task.Name(), m.ID, err)
				}
				outcomes = append(outcomes, outs...)
			}
			lastID = m.ID
			after = m.ID
		}
		w.advance(cursorName, lastID)
		if len(page) < w.cfg.BatchSize {
			break
		}
	}
	for _, task := range w.globalTasks {
		outs, err := task.Run(ctx, w.env)
		if err != nil {
			return outcomes, fmt.Errorf("global task %s: %w", task.Name(), err)
		}
		outcomes = append(outcomes, outs...)
	}
	w.tick++
	if len(w.lowFreq) > 0 && w.tick%10 == 0 {
		for _, task := range w.lowFreq {
			outs, err := task.Run(ctx, w.env)
			if err != nil {
				return outcomes, fmt.Errorf("low-frequency task %s: %w", task.Name(), err)
			}
			outcomes = append(outcomes, outs...)
		}
	}
	return outcomes, nil
}

// workerScanner is the optional wide scan (includes lifecycle statuses).
type workerScanner interface {
	ListMemoriesForWorker(ctx context.Context, afterID domain.MemoryID, limit int) ([]domain.Memory, error)
}

func (w *Worker) scan(ctx context.Context, after domain.MemoryID, limit int) ([]domain.Memory, error) {
	if sc, ok := w.env.Store.(workerScanner); ok {
		return sc.ListMemoriesForWorker(ctx, after, limit)
	}
	return w.env.Store.ListMemoriesForVectorIndex(ctx, after, limit)
}

func (w *Worker) advance(name string, id domain.MemoryID) {
	if w.env.Cursor == nil {
		return
	}
	_ = w.env.Cursor.SetWorkerCursor(context.Background(), name, string(id))
}

// Start runs RunOnce every Interval until ctx is cancelled.
func (w *Worker) Start(ctx context.Context) error {
	ticker := time.NewTicker(w.cfg.Interval)
	defer ticker.Stop()
	for {
		if _, err := w.RunOnce(ctx); err != nil {
			if w.env.Logger != nil {
				w.env.Logger.Error("background worker tick failed", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// SortedByKind returns outcomes grouped for reporting.
func SortOutcomes(outcomes []Outcome) []Outcome {
	out := append([]Outcome(nil), outcomes...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

var _ = ports.ErrNotFound
