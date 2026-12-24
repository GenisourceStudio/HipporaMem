// Package httpapi exposes both the legacy HTTP API and the Core-backed API.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"hippora/internal/application"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// CoreServer exposes the new Core through a versioned HTTP surface. It is kept
// separate from Server so the legacy Event ingestion/runtime remains available
// until its dedicated cutover stage.
type CoreServer struct {
	api        application.API
	authorizer Authorizer
	logger     *slog.Logger
	metrics    *coreMetrics
	guard      CoreGuardFunc
}

// CoreGuardFunc is an optional authorization hook (AGT-007). It is supplied by
// the composition root (e.g. via the coreadapter package) and receives the
// authenticated Principal plus the target Core Scope. A non-nil error must be
// treated as denied (default deny). When nil, existing principal checks are
// the only authorization.
type CoreGuardFunc func(ctx context.Context, entry string, op string, p Principal, target domain.Scope) error

func NewCore(api application.API, authorizer Authorizer, logger *slog.Logger) *CoreServer {
	if logger == nil {
		logger = slog.Default()
	}
	return &CoreServer{api: api, authorizer: authorizer, logger: logger, metrics: &coreMetrics{byRoute: map[string]int64{}}}
}

// WithAuthorizationGuard attaches an optional, transport-agnostic scope Guard
// (AGT-007). It is additive: when nil, existing principal checks remain the
// authoritative authorization path. Reusing the shared Guard avoids drift
// between HTTP, MCP and retrieval entry points when a composition root opts in.
func (s *CoreServer) WithAuthorizationGuard(guard CoreGuardFunc) *CoreServer {
	if s != nil {
		s.guard = guard
	}
	return s
}

// ServeHTTP applies request-level observability (structured logs + metrics)
// around the Core handler. Only route labels are recorded; query strings and
// request bodies are never logged.
func (s *CoreServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	withCoreObservability(http.HandlerFunc(s.serveCore), s.logger, s.metrics).ServeHTTP(w, r)
}

func (s *CoreServer) serveCore(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.api == nil {
		writeError(w, http.StatusServiceUnavailable, "CORE_UNAVAILABLE", "Core API is unavailable")
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("panic in Core HTTP handler", "error", recovered, "path", r.URL.Path)
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
		}
	}()
	switch {
	case r.URL.Path == "/health":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "hippora-core"})
	case r.URL.Path == "/api/v2/recall":
		s.handleCoreRecall(w, r)
	case r.URL.Path == "/api/v2/events/ingest":
		s.handleCoreIngest(w, r)
	case r.URL.Path == "/api/v2/memories":
		s.handleCoreMemories(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/v2/memories/"):
		s.handleCoreMemory(w, r)
	default:
		http.NotFound(w, r)
	}
}

type coreCreateMemoryRequest struct {
	Type       string            `json:"type"`
	Content    string            `json:"content"`
	Scope      domain.Scope      `json:"scope"`
	Importance float64           `json:"importance"`
	Confidence float64           `json:"confidence"`
	Tags       []string          `json:"tags"`
	Entities   []string          `json:"entities"`
	Metadata   map[string]string `json:"metadata"`
	SourceRef  string            `json:"source_ref"`
}

type coreUpdateMemoryRequest struct {
	Type       *string            `json:"type"`
	Content    *string            `json:"content"`
	Importance *float64           `json:"importance"`
	Confidence *float64           `json:"confidence"`
	Tags       *[]string          `json:"tags"`
	Entities   *[]string          `json:"entities"`
	Metadata   *map[string]string `json:"metadata"`
	SourceRef  *string            `json:"source_ref"`
}

// coreIngestRequest is the normalized-event payload for the Core ingest seam.
// It deliberately does not carry raw session payloads.
type coreIngestRequest struct {
	EventID        string            `json:"event_id"`
	AgentID        string            `json:"agent_id"`
	SessionID      string            `json:"session_id"`
	EventType      string            `json:"event_type"`
	Actor          string            `json:"actor"`
	Content        string            `json:"content"`
	OccurredAt     string            `json:"occurred_at"`
	SourceURI      string            `json:"source_uri"`
	SourceRecordID string            `json:"source_record_id"`
	Scope          domain.Scope      `json:"scope"`
	Metadata       map[string]string `json:"metadata"`
}

type coreRecallRequest struct {
	Query                 string `json:"query"`
	Intent                string `json:"intent"`
	IncludeArchived       bool   `json:"include_archived"`
	DisableGraphExpansion bool   `json:"disable_graph_expansion"`
	TopK                  int    `json:"top_k"`
	CandidateLimit        int    `json:"candidate_limit"`
	TokenBudget           int    `json:"token_budget"`
	MaxGraphDepth         int    `json:"max_graph_depth"`
	MaxNeighborsPerNode   int    `json:"max_neighbors_per_node"`
}

// guardCheck enforces the optional AGT-007 scope guard. It returns false and
// writes 403 when denied; nil guard means existing principal checks remain
// authoritative (backwards compatible).
func (s *CoreServer) guardCheck(w http.ResponseWriter, r *http.Request, principal Principal, op string, target domain.Scope) bool {
	if s.guard == nil {
		return true
	}
	if err := s.guard(r.Context(), "api", op, principal, target); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "scope authorization denied")
		return false
	}
	return true
}

func (s *CoreServer) principal(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	principal, err := ResolvePrincipal(r.Context(), r, s.authorizer)
	if err == nil {
		return principal, true
	}
	if errors.Is(err, ErrUnauthenticated) {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required")
		return Principal{}, false
	}
	if errors.Is(err, ErrForbidden) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "caller is not authorized")
		return Principal{}, false
	}
	s.logger.Warn("HTTP authorization failed", "error", err)
	writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required")
	return Principal{}, false
}

func (s *CoreServer) handleCoreMemories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	principal, ok := s.principal(w, r)
	if !ok {
		return
	}
	var req coreCreateMemoryRequest
	if err := decodeCoreJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}
	if !principal.CanWrite(req.Scope) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "caller cannot write to this scope")
		return
	}
	result, err := s.api.CreateMemory(r.Context(), coreapp.CreateMemoryInput{
		Type: req.Type, Content: req.Content, Scope: req.Scope, Importance: req.Importance,
		Confidence: req.Confidence, Tags: req.Tags, Entities: req.Entities, Metadata: req.Metadata,
		SourceRef: req.SourceRef, IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		s.writeCoreError(w, err, "create memory")
		return
	}
	writeJSON(w, http.StatusCreated, result.Memory)
}

func (s *CoreServer) handleCoreRecall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	principal, ok := s.principal(w, r)
	if !ok {
		return
	}
	var req coreRecallRequest
	if err := decodeCoreJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}
	for _, scope := range principal.ReadableScopes {
		if !s.guardCheck(w, r, principal, "read", scope) {
			return
		}
	}
	result, err := s.api.Recall(r.Context(), coreapp.RetrievalInput{
		Query: req.Query, Intent: req.Intent, VisibleScopes: append([]domain.Scope(nil), principal.ReadableScopes...),
		IncludeArchived: req.IncludeArchived, DisableGraphExpansion: req.DisableGraphExpansion,
		TopK: req.TopK, CandidateLimit: req.CandidateLimit, TokenBudget: req.TokenBudget,
		MaxGraphDepth: req.MaxGraphDepth, MaxNeighborsPerNode: req.MaxNeighborsPerNode,
	})
	if err != nil {
		s.writeCoreError(w, err, "recall")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *CoreServer) handleCoreIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	principal, ok := s.principal(w, r)
	if !ok {
		return
	}
	var req coreIngestRequest
	if err := decodeCoreJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}
	// The Domain Policy resolves the final write scope; require that the
	// caller can write to the scope they declared for this event.
	if !principal.CanWrite(req.Scope) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "caller cannot write to this scope")
		return
	}
	var occurred time.Time
	if strings.TrimSpace(req.OccurredAt) != "" {
		parsed, err := time.Parse(time.RFC3339Nano, req.OccurredAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid occurred_at")
			return
		}
		occurred = parsed
	}
	result, err := s.api.IngestEvent(r.Context(), application.IngestEventInput{
		EventID: req.EventID, AgentID: req.AgentID, SessionID: req.SessionID,
		EventType: req.EventType, Actor: req.Actor, Content: req.Content, OccurredAt: occurred,
		SourceURI: req.SourceURI, SourceRecordID: req.SourceRecordID, Metadata: req.Metadata,
	})
	if err != nil {
		s.writeCoreError(w, err, "ingest event")
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (s *CoreServer) handleCoreMemory(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.principal(w, r)
	if !ok {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v2/memories/"), "/")
	if path == "" || strings.Contains(path, "/") {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "memory id required")
		return
	}
	id := domain.MemoryID(path)
	switch r.Method {
	case http.MethodGet, http.MethodPatch, http.MethodDelete, http.MethodPost:
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	memory, err := s.api.GetMemory(r.Context(), id)
	if err != nil {
		s.writeCoreError(w, err, "get memory")
		return
	}
	if !principal.CanRead(memory.Scope) {
		writeError(w, http.StatusNotFound, "MEMORY_NOT_FOUND", "memory not found")
		return
	}
	if r.Method != http.MethodGet {
		if !s.guardCheck(w, r, principal, "write", memory.Scope) {
			return
		}
	} else {
		if !s.guardCheck(w, r, principal, "read", memory.Scope) {
			return
		}
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, memory)
	case http.MethodPatch:
		if !principal.CanWrite(memory.Scope) {
			writeError(w, http.StatusNotFound, "MEMORY_NOT_FOUND", "memory not found")
			return
		}
		var req coreUpdateMemoryRequest
		if err := decodeCoreJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
			return
		}
		result, err := s.api.UpdateMemory(r.Context(), id, coreapp.UpdateMemoryInput{
			Type: req.Type, Content: req.Content, Importance: req.Importance, Confidence: req.Confidence,
			Tags: req.Tags, Entities: req.Entities, Metadata: req.Metadata, SourceRef: req.SourceRef,
			IdempotencyKey: r.Header.Get("Idempotency-Key"),
		})
		if err != nil {
			s.writeCoreError(w, err, "update memory")
			return
		}
		writeJSON(w, http.StatusOK, result.Memory)
	case http.MethodDelete:
		if !principal.CanWrite(memory.Scope) {
			writeError(w, http.StatusNotFound, "MEMORY_NOT_FOUND", "memory not found")
			return
		}
		result, err := s.api.DeleteMemory(r.Context(), id, r.Header.Get("Idempotency-Key"))
		if err != nil {
			s.writeCoreError(w, err, "delete memory")
			return
		}
		writeJSON(w, http.StatusOK, result.Memory)
	case http.MethodPost:
		if !principal.CanWrite(memory.Scope) {
			writeError(w, http.StatusNotFound, "MEMORY_NOT_FOUND", "memory not found")
			return
		}
		switch r.URL.Query().Get("action") {
		case "archive":
			result, err := s.api.ArchiveMemory(r.Context(), id, r.Header.Get("Idempotency-Key"))
			if err != nil {
				s.writeCoreError(w, err, "archive memory")
				return
			}
			writeJSON(w, http.StatusOK, result.Memory)
		case "restore":
			result, err := s.api.RestoreMemory(r.Context(), id, r.Header.Get("Idempotency-Key"))
			if err != nil {
				s.writeCoreError(w, err, "restore memory")
				return
			}
			writeJSON(w, http.StatusOK, result.Memory)
		default:
			writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "action must be archive or restore")
		}
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	}
}

func decodeCoreJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

func (s *CoreServer) writeCoreError(w http.ResponseWriter, err error, operation string) {
	if errors.Is(err, ports.ErrNotFound) {
		writeError(w, http.StatusNotFound, "MEMORY_NOT_FOUND", "memory not found")
		return
	}
	if errors.Is(err, ports.ErrIdempotencyConflict) {
		writeError(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "idempotency key conflict")
		return
	}
	s.logger.Error("Core HTTP operation failed", "operation", operation, "error", err)
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "operation failed")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}
