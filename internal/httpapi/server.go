// Package httpapi exposes Hippora's HTTP API (docs 13). Round 2 adds the event
// ingestion endpoint; memory CRUD and search land in later rounds.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"hippora/internal/app"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

// Server is the HTTP handler for the Hippora local API.
type Server struct {
	mux       *http.ServeMux
	ingest    *app.IngestService
	retrieval *app.RetrievalService
	memories  *app.MemoryService
	logger    *slog.Logger
	trigger   *app.SummaryTrigger
}

// New builds a Server with its routes registered.
func New(ingest *app.IngestService, retrieval *app.RetrievalService, memories *app.MemoryService, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{mux: http.NewServeMux(), ingest: ingest, retrieval: retrieval, memories: memories, logger: logger}
	s.mux.HandleFunc("/health", s.handleHealth)
	s.mux.HandleFunc("/api/v1/events", s.handleIngestEvent)
	s.mux.HandleFunc("/api/v1/memories", s.handleMemories)
	s.mux.HandleFunc("/api/v1/memories/", s.handleMemoryByID)
	s.mux.HandleFunc("/api/v1/memories/search", s.handleSearch)
	s.mux.HandleFunc("/api/v1/context/build", s.handleContextBuild)
	return s
}

// WithSummaryTrigger attaches a background summary trigger so ingested turns
// are accumulated for SoMem-style distillation.
func (s *Server) WithSummaryTrigger(t *app.SummaryTrigger) *Server {
	s.trigger = t
	return s
}

// ServeHTTP implements http.Handler with panic recovery so a handler panic
// returns a clean 500 instead of an empty 200 response.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			s.logger.Error("panic in handler", "err", rec, "path", r.URL.Path)
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
		}
	}()
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "hippora",
	})
}

// ingestEventRequest mirrors the event payload (docs 13 §7.2).
type ingestEventRequest struct {
	EventType      string           `json:"event_type"`
	Scope          app.Scope        `json:"scope"`
	OccurredAt     string           `json:"occurred_at"`
	Source         app.SourceInput  `json:"source"`
	Content        app.ContentInput `json:"content"`
	IdempotencyKey string           `json:"-"`
}

func (s *Server) handleIngestEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}

	var req ingestEventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}

	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		idempotencyKey = r.Header.Get("idempotency-key")
	}

	result, err := s.ingest.Ingest(r.Context(), app.IngestInput{
		EventType:      req.EventType,
		Scope:          req.Scope,
		OccurredAt:     req.OccurredAt,
		Source:         req.Source,
		Content:        req.Content,
		IdempotencyKey: idempotencyKey,
	})
	if err == nil && s.trigger != nil && !result.Duplicate {
		if oerr := s.trigger.Observe(r.Context(), req.Scope.AgentID, req.Scope.ProjectID,
			storage.SummaryTurn{Speaker: req.Source.SourceRef, DiaID: result.EventID, Text: req.Content.Text}); oerr != nil {
			s.logger.Warn("summary observe failed", "err", oerr)
		}
	}
	if err != nil {
		s.logger.Error("ingest failed", "err", err)
		var nf *storage.ErrNotFound
		if errors.As(err, &nf) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", nf.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ingest failed")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"event_id":          result.EventID,
		"status":            result.Status,
		"processing_status": result.ProcessingStatus,
	})
}

// searchRequest mirrors the search payload (docs 13 §7.7).
type searchRequest struct {
	Query       string        `json:"query"`
	Scope       app.Scope     `json:"scope"`
	Filters     searchFilters `json:"filters"`
	TopK        int           `json:"top_k"`
	TokenBudget int           `json:"token_budget"`
}

type searchFilters struct {
	CognitiveTypes    []string `json:"cognitive_types"`
	ContentCategories []string `json:"content_categories"`
	IncludeArchived   bool     `json:"include_archived"`
	AsOf              string   `json:"as_of"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	var req searchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}

	filters := app.SearchFilters{
		IncludeArchived: req.Filters.IncludeArchived,
	}
	for _, ct := range req.Filters.CognitiveTypes {
		filters.CognitiveTypes = append(filters.CognitiveTypes, domain.CognitiveType(ct))
	}
	for _, cc := range req.Filters.ContentCategories {
		filters.ContentCategories = append(filters.ContentCategories, domain.ContentCategory(cc))
	}
	if req.Filters.AsOf != "" {
		if t, err := time.Parse(time.RFC3339, req.Filters.AsOf); err == nil {
			filters.AsOf = &t
		}
	}

	out, err := s.retrieval.Search(r.Context(), app.SearchInput{
		Query:       req.Query,
		Scope:       req.Scope,
		Filters:     filters,
		TopK:        req.TopK,
		TokenBudget: req.TokenBudget,
	})
	if err != nil {
		s.logger.Error("search failed", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "search failed")
		return
	}
	writeJSON(w, http.StatusOK, out.Bundle)
}

// contextBuildRequest mirrors the context build payload (docs 13 §7.8).
type contextBuildRequest struct {
	Task        string    `json:"task"`
	Scope       app.Scope `json:"scope"`
	TokenBudget int       `json:"token_budget"`
}

func (s *Server) handleContextBuild(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	var req contextBuildRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}

	// Context build is search over the task text with a budget (docs 07 §11).
	out, err := s.retrieval.Search(r.Context(), app.SearchInput{
		Query:       req.Task,
		Scope:       req.Scope,
		TopK:        20,
		TokenBudget: req.TokenBudget,
	})
	if err != nil {
		s.logger.Error("context build failed", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "context build failed")
		return
	}
	writeJSON(w, http.StatusOK, out.Bundle)
}

// handleMemories handles POST /api/v1/memories (explicit memory create).
func (s *Server) handleMemories(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.handleCreateMemory(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	}
}

// createMemoryRequest mirrors docs 13 §7.3.
type createMemoryRequest struct {
	Scope           app.Scope `json:"scope"`
	CognitiveType   string    `json:"cognitive_type"`
	ContentCategory string    `json:"content_category"`
	Content         string    `json:"content"`
	Confidence      float64   `json:"confidence"`
	Importance      float64   `json:"importance"`
}

func (s *Server) handleCreateMemory(w http.ResponseWriter, r *http.Request) {
	var req createMemoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}
	if req.Content == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "content is required")
		return
	}

	m, err := s.memories.Create(r.Context(), app.CreateMemoryInput{
		Scope:           req.Scope,
		CognitiveType:   domain.CognitiveType(req.CognitiveType),
		ContentCategory: domain.ContentCategory(req.ContentCategory),
		Content:         req.Content,
		Confidence:      req.Confidence,
		Importance:      req.Importance,
	})
	if err != nil {
		s.logger.Error("create memory failed", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "create memory failed")
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

// requestScope extracts the requesting agent/project context for direct
// memory access. Personal memories remain available with an empty scope.
func requestScope(r *http.Request) app.Scope {
	return app.Scope{
		AgentID:   r.URL.Query().Get("agent_id"),
		ProjectID: r.URL.Query().Get("project_id"),
	}
}

// handleMemoryByID handles GET/PATCH/DELETE /api/v1/memories/{id}.
func (s *Server) handleMemoryByID(w http.ResponseWriter, r *http.Request) {
	id := domain.ID(r.URL.Path[len("/api/v1/memories/"):])
	if id == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "memory id required")
		return
	}

	switch r.Method {
	case http.MethodGet:
		m, err := s.memories.GetScoped(r.Context(), id, requestScope(r))
		if err != nil {
			s.writeNotFoundOrError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, m)
	case http.MethodPatch:
		s.handleUpdateMemory(w, r, id)
	case http.MethodDelete:
		if err := s.memories.DeleteScoped(r.Context(), id, requestScope(r)); err != nil {
			s.writeNotFoundOrError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	}
}

// updateMemoryRequest mirrors docs 13 §7.5.
type updateMemoryRequest struct {
	Scope           app.Scope `json:"scope"`
	Content         *string  `json:"content"`
	CognitiveType   *string  `json:"cognitive_type"`
	ContentCategory *string  `json:"content_category"`
	Confidence      *float64 `json:"confidence"`
	Importance      *float64 `json:"importance"`
	Status          *string  `json:"status"`
}

func (s *Server) handleUpdateMemory(w http.ResponseWriter, r *http.Request, id domain.ID) {
	var req updateMemoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body")
		return
	}

	in := app.UpdateInput{
		Content:    req.Content,
		Confidence: req.Confidence,
		Importance: req.Importance,
	}
	if req.CognitiveType != nil {
		ct := domain.CognitiveType(*req.CognitiveType)
		in.CognitiveType = &ct
	}
	if req.ContentCategory != nil {
		cc := domain.ContentCategory(*req.ContentCategory)
		in.ContentCategory = &cc
	}
	if req.Status != nil {
		st := domain.LifecycleStatus(*req.Status)
		in.Status = &st
	}

	m, err := s.memories.UpdateScoped(r.Context(), id, req.Scope, in)
	if err != nil {
		s.writeNotFoundOrError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) writeNotFoundOrError(w http.ResponseWriter, err error) {
	var nf *storage.ErrNotFound
	if errors.As(err, &nf) {
		writeError(w, http.StatusNotFound, "MEMORY_NOT_FOUND", "memory not found")
		return
	}
	s.logger.Error("memory operation failed", "err", err)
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
