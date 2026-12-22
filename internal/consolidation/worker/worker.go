package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	closers     []io.Closer
	tick        int
}

// New creates a Worker. tasks and globalTasks are optional.
func New(cfg Config, env Env, tasks []Task, globalTasks []GlobalTask) *Worker {
	return &Worker{cfg: cfg.normalized(), env: env, tasks: tasks, globalTasks: globalTasks}
}

// WithClosers registers resources to release when the worker is closed.
func (w *Worker) WithClosers(c ...io.Closer) *Worker {
	w.closers = append(w.closers, c...)
	return w
}

// Close releases resources held by the worker (e.g. the consolidation plan
// repository). It is safe to call more than once.
func (w *Worker) Close() error {
	if w == nil {
		return nil
	}
	var firstErr error
	for _, c := range w.closers {
		if c == nil {
			continue
		}
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	w.closers = nil
	return firstErr
}

// HasTask reports whether a per-memory task with the given name is registered.
func (w *Worker) HasTask(name string) bool {
	if w == nil {
		return false
	}
	for _, t := range w.tasks {
		if t.Name() == name {
			return true
		}
	}
	return false
}

// WithLowFrequencyTasks registers tasks that run every N ticks (e.g. reinforcement).
func (w *Worker) WithLowFrequencyTasks(tasks ...GlobalTask) *Worker {
	w.lowFreq = append(w.lowFreq, tasks...)
	return w
}

// RunOnce executes one full tick with per-task cursors (worker_cursor rows
// named "task:<name>"). Each Task scans Memories after its own cursor and
// advances its own cursor after every processed page; a failure in one task no
// longer blocks the others. Global tasks run once per tick.
func (w *Worker) RunOnce(ctx context.Context) ([]Outcome, error) {
	if w == nil || w.env.Store == nil {
		return nil, errors.New("background worker is not configured")
	}
	if w.env.Cursor == nil {
		return nil, errors.New("background worker cursor store is not configured")
	}
	outcomes := make([]Outcome, 0)
	var errs []error
	for _, task := range w.tasks {
		outs, err := w.runTask(ctx, task)
		outcomes = append(outcomes, outs...)
		if err != nil {
			errs = append(errs, fmt.Errorf("task %s: %w", task.Name(), err))
		}
	}
	for _, task := range w.globalTasks {
		outs, err := task.Run(ctx, w.env)
		outcomes = append(outcomes, outs...)
		if err != nil {
			errs = append(errs, fmt.Errorf("global task %s: %w", task.Name(), err))
		}
	}
	w.tick++
	if len(w.lowFreq) > 0 && w.tick%10 == 0 {
		for _, task := range w.lowFreq {
			outs, err := task.Run(ctx, w.env)
			outcomes = append(outcomes, outs...)
			if err != nil {
				errs = append(errs, fmt.Errorf("low-frequency task %s: %w", task.Name(), err))
			}
		}
	}
	return outcomes, errors.Join(errs...)
}

// runTask scans Memories after task's cursor and calls ProcessNew for each.
// The cursor is advanced per page only after every Memory of the page was
// processed (crash re-scans the page; idempotent task logic prevents duplicates).
func (w *Worker) runTask(ctx context.Context, task Task) ([]Outcome, error) {
	cursorName := "task:" + task.Name()
	afterUpdatedAt, afterID := "", domain.MemoryID("")
	if raw, err := w.env.Cursor.GetWorkerCursor(ctx, cursorName); err == nil && raw != "" {
		if c, ok := decodeWorkerCursor(raw); ok {
			afterUpdatedAt, afterID = c.UpdatedAt, domain.MemoryID(c.ID)
		}
	} else if err != nil {
		return nil, err
	}
	outcomes := make([]Outcome, 0)
	lastUpdatedAt, lastID := afterUpdatedAt, afterID
	for {
		page, err := w.scan(ctx, afterUpdatedAt, afterID, w.cfg.BatchSize)
		if err != nil {
			return outcomes, fmt.Errorf("scan memories: %w", err)
		}
		if len(page) == 0 {
			break
		}
		for i := range page {
			m := page[i]
			outs, err := task.ProcessNew(ctx, m, w.env)
			if err != nil {
				w.advance(cursorName, lastUpdatedAt, lastID)
				return outcomes, fmt.Errorf("memory %s: %w", m.ID, err)
			}
			outcomes = append(outcomes, outs...)
			lastUpdatedAt, lastID = formatWorkerUpdatedAt(m.UpdatedAt), m.ID
			afterUpdatedAt, afterID = lastUpdatedAt, lastID
		}
		w.advance(cursorName, lastUpdatedAt, lastID)
		if len(page) < w.cfg.BatchSize {
			break
		}
	}
	return outcomes, nil
}

// workerScanner is the optional wide scan (includes lifecycle statuses) using
// a (updated_at, id) keyset so new random-id Memories are not skipped.
type workerScanner interface {
	ListMemoriesForWorker(ctx context.Context, afterUpdatedAt string, afterID domain.MemoryID, limit int) ([]domain.Memory, error)
}

func (w *Worker) scan(ctx context.Context, afterUpdatedAt string, afterID domain.MemoryID, limit int) ([]domain.Memory, error) {
	if sc, ok := w.env.Store.(workerScanner); ok {
		return sc.ListMemoriesForWorker(ctx, afterUpdatedAt, afterID, limit)
	}
	return w.env.Store.ListMemoriesForVectorIndex(ctx, afterID, limit)
}

type workerCursor struct {
	UpdatedAt string `json:"updated_at"`
	ID        string `json:"id"`
}

func decodeWorkerCursor(raw string) (workerCursor, bool) {
	var c workerCursor
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.UpdatedAt == "" {
		return workerCursor{}, false
	}
	return c, true
}

func formatWorkerUpdatedAt(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func (w *Worker) advance(name, updatedAt string, id domain.MemoryID) {
	if w.env.Cursor == nil {
		return
	}
	raw, _ := json.Marshal(workerCursor{UpdatedAt: updatedAt, ID: string(id)})
	_ = w.env.Cursor.SetWorkerCursor(context.Background(), name, string(raw))
}

// Start runs RunOnce every Interval until ctx is cancelled.
func (w *Worker) Start(ctx context.Context) error {
	ticker := time.NewTicker(w.cfg.Interval)
	defer ticker.Stop()
	for {
		outs, err := w.RunOnce(ctx)
		if err != nil {
			if w.env.Logger != nil {
				w.env.Logger.Error("background worker tick failed", "err", err)
			}
		}
		if w.env.Logger != nil && len(outs) > 0 {
			w.env.Logger.Info("background worker tick", "outcomes", len(outs))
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
