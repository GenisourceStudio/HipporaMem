package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// CoreRequestMetrics is a thread-safe snapshot of Core HTTP request counters.
// Only route labels and status classes are recorded — never query strings,
// bodies, credentials or Memory content.
type CoreRequestMetrics struct {
	Total        int64            `json:"total"`
	ByRoute      map[string]int64 `json:"by_route"`
	Status2xx    int64            `json:"status_2xx"`
	Status4xx    int64            `json:"status_4xx"`
	Status5xx    int64            `json:"status_5xx"`
	LatencySumNS int64            `json:"latency_sum_ns"`
}

type coreMetrics struct {
	total      atomic.Int64
	s2xx       atomic.Int64
	s4xx       atomic.Int64
	s5xx       atomic.Int64
	latencySum atomic.Int64
	mu         sync.Mutex
	byRoute    map[string]int64
}

func (m *coreMetrics) record(route string, status int, elapsed time.Duration) {
	m.total.Add(1)
	switch {
	case status >= 500:
		m.s5xx.Add(1)
	case status >= 400:
		m.s4xx.Add(1)
	default:
		m.s2xx.Add(1)
	}
	m.latencySum.Add(int64(elapsed))
	m.mu.Lock()
	m.byRoute[route]++
	m.mu.Unlock()
}

func (m *coreMetrics) snapshot() CoreRequestMetrics {
	m.mu.Lock()
	byRoute := make(map[string]int64, len(m.byRoute))
	for k, v := range m.byRoute {
		byRoute[k] = v
	}
	m.mu.Unlock()
	return CoreRequestMetrics{Total: m.total.Load(), ByRoute: byRoute, Status2xx: m.s2xx.Load(), Status4xx: m.s4xx.Load(), Status5xx: m.s5xx.Load(), LatencySumNS: m.latencySum.Load()}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// coreRouteLabel maps a URL path to a fixed route label (never the raw path,
// which may include Memory IDs or other sensitive identifiers).
func coreRouteLabel(path string) string {
	switch {
	case path == "/health":
		return "health"
	case path == "/api/v2/recall":
		return "recall"
	case path == "/api/v2/memories":
		return "memories"
	case path == "/api/v2/events/ingest":
		return "ingest"
	case strings.HasPrefix(path, "/api/v2/memories/"):
		return "memory_by_id"
	default:
		return "not_found"
	}
}

// withCoreObservability wraps the Core handler with structured request logging
// and metrics. It records only method, route label, status class and duration.
func withCoreObservability(next http.Handler, logger *slog.Logger, metrics *coreMetrics) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		route := coreRouteLabel(r.URL.Path)
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		elapsed := time.Since(start)
		metrics.record(route, status, elapsed)
		// INF-011/D4: allow-listed fields only — never query strings, request
		// bodies, raw paths (Memory IDs) or credentials (ops.SafeHTTPFields is
		// the independently tested equivalent of this fixed field set).
		logger.Info("core http request", "route", route, "status", status, "duration_ms", elapsed.Milliseconds())
	})
}

// MetricsSnapshot returns a thread-safe copy of the Core HTTP request metrics.
func (s *CoreServer) MetricsSnapshot() CoreRequestMetrics {
	if s == nil || s.metrics == nil {
		return CoreRequestMetrics{ByRoute: map[string]int64{}}
	}
	return s.metrics.snapshot()
}
