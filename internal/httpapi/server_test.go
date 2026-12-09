package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// fakeModel implements app.Model without calling a gateway.
type fakeModel struct {
	extract func(text string) *domain.ExtractionResult
}

func (f *fakeModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, app.Usage, error) {
	if f.extract != nil {
		return f.extract(text), app.Usage{}, nil
	}
	return &domain.ExtractionResult{}, app.Usage{}, nil
}

func (f *fakeModel) Compare(ctx context.Context, c, e string) (domain.ResolutionKind, app.Usage, error) {
	return domain.ResolutionNew, app.Usage{}, nil
}

func (f *fakeModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, app.Usage, error) {
	return nil, app.Usage{}, nil
}

func (f *fakeModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return "", nil
}

func (f *fakeModel) Answer(ctx context.Context, question string, contexts []string) (string, app.Usage, error) {
	return "", app.Usage{}, nil
}

func (f *fakeModel) Judge(ctx context.Context, question, reference, predicted string) (bool, app.Usage, error) {
	return false, app.Usage{}, nil
}

func newTestServer(t *testing.T) (*Server, *sqlite.Store) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	model := &fakeModel{}
	embedder := lexvec.NewEmbedder()
	index := lexvec.NewIndex()
	indexer := app.NewVectorIndexer(embedder, index)

	ingest := app.NewIngestService(store, model, app.UUID, nil, indexer)
	retrieval := app.NewRetrievalService(store, embedder, index)
	memories := app.NewMemoryService(store, app.UUID, indexer)

	return New(ingest, retrieval, memories, nil), store
}

func doRequest(t *testing.T, s *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestHealth(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doRequest(t, s, http.MethodGet, "/health", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["status"] != "ok" {
		t.Errorf("health body = %v", body)
	}
}

func TestMemoryCRUDRoundTrip(t *testing.T) {
	s, _ := newTestServer(t)

	// Create.
	rec := doRequest(t, s, http.MethodPost, "/api/v1/memories",
		`{"scope":{"agent_id":"a","project_id":"p"},"cognitive_type":"semantic","content_category":"project_fact","content":"测试记忆内容","confidence":0.9,"importance":0.8}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created domain.Memory
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	if created.ID == "" {
		t.Fatal("created memory has empty id")
	}

	// Get.
	rec = doRequest(t, s, http.MethodGet, "/api/v1/memories/"+created.ID.String()+"?agent_id=a&project_id=p", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// Update.
	rec = doRequest(t, s, http.MethodPatch, "/api/v1/memories/"+created.ID.String(),
		`{"scope":{"agent_id":"a","project_id":"p"},"content":"更新后的内容","importance":0.95}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var updated domain.Memory
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Content != "更新后的内容" {
		t.Errorf("updated content = %q", updated.Content)
	}
	if updated.CurrentVersion != 2 {
		t.Errorf("current version = %d, want 2", updated.CurrentVersion)
	}

	// Delete.
	rec = doRequest(t, s, http.MethodDelete, "/api/v1/memories/"+created.ID.String()+"?agent_id=a&project_id=p", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d", rec.Code)
	}

	// Get after delete → 404.
	rec = doRequest(t, s, http.MethodGet, "/api/v1/memories/"+created.ID.String()+"?agent_id=a&project_id=p", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("get after delete status = %d, want 404", rec.Code)
	}
}


func TestMemoryCRUDEnforcesAgentPrivateScope(t *testing.T) {
	s, _ := newTestServer(t)

	rec := doRequest(t, s, http.MethodPost, "/api/v1/memories",
		`{"scope":{"type":"agent_private","agent_id":"agent-a"},"cognitive_type":"semantic","content_category":"note","content":"Agent A private memory","confidence":0.9,"importance":0.8}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create private memory: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created domain.Memory
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// Another agent must not be able to read the private memory by ID.
	rec = doRequest(t, s, http.MethodGet,
		"/api/v1/memories/"+created.ID.String()+"?agent_id=agent-b", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("out-of-scope GET status=%d, want 404", rec.Code)
	}

	// Nor may it update the memory by ID.
	rec = doRequest(t, s, http.MethodPatch, "/api/v1/memories/"+created.ID.String(),
		`{"scope":{"agent_id":"agent-b"},"content":"unauthorized overwrite"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("out-of-scope PATCH status=%d, want 404", rec.Code)
	}

	// Nor may it delete the memory by ID.
	rec = doRequest(t, s, http.MethodDelete,
		"/api/v1/memories/"+created.ID.String()+"?agent_id=agent-b", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("out-of-scope DELETE status=%d, want 404", rec.Code)
	}

	// The owning agent can still read the memory.
	rec = doRequest(t, s, http.MethodGet,
		"/api/v1/memories/"+created.ID.String()+"?agent_id=agent-a", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("in-scope GET status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}
}

func TestSearchAndContext(t *testing.T) {
	s, _ := newTestServer(t)

	// Seed via create.
	rec := doRequest(t, s, http.MethodPost, "/api/v1/memories",
		`{"scope":{"agent_id":"a","project_id":"p"},"cognitive_type":"semantic","content_category":"project_fact","content":"Hippora 使用 SQLite 数据库","confidence":0.9,"importance":0.8}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d", rec.Code)
	}

	// Search.
	rec = doRequest(t, s, http.MethodPost, "/api/v1/memories/search",
		`{"query":"SQLite","scope":{"agent_id":"a","project_id":"p"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d", rec.Code)
	}
	var bundle domain.ContextBundle
	if err := json.Unmarshal(rec.Body.Bytes(), &bundle); err != nil {
		t.Fatalf("unmarshal search: %v", err)
	}
	if len(bundle.Items) == 0 {
		t.Error("search returned no items")
	}

	// Context build.
	rec = doRequest(t, s, http.MethodPost, "/api/v1/context/build",
		`{"task":"数据库方案","scope":{"agent_id":"a","project_id":"p"},"token_budget":500}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("context build status = %d", rec.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doRequest(t, s, http.MethodGet, "/api/v1/memories/search", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("search GET status = %d, want 405", rec.Code)
	}
}

func TestInvalidJSON(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doRequest(t, s, http.MethodPost, "/api/v1/memories", `{not json`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid json status = %d, want 400", rec.Code)
	}
}

func TestUpdateRejectsInvalidStatus(t *testing.T) {
	s, _ := newTestServer(t)

	rec := doRequest(t, s, http.MethodPost, "/api/v1/memories",
		`{"scope":{"agent_id":"a","project_id":"p"},"cognitive_type":"semantic","content_category":"project_fact","content":"测试","confidence":0.9,"importance":0.8}`)
	var created domain.Memory
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	// Invalid status must be rejected (not silently ignored).
	rec = doRequest(t, s, http.MethodPatch, "/api/v1/memories/"+created.ID.String(), `{"scope":{"agent_id":"a","project_id":"p"},"status":"bogus"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("invalid status should error, got %d", rec.Code)
	}

	// Illegal transition active -> rejected must be rejected.
	rec = doRequest(t, s, http.MethodPatch, "/api/v1/memories/"+created.ID.String(), `{"scope":{"agent_id":"a","project_id":"p"},"status":"rejected"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("illegal transition should error, got %d", rec.Code)
	}

	// Legal transition active -> archived should succeed.
	rec = doRequest(t, s, http.MethodPatch, "/api/v1/memories/"+created.ID.String(), `{"scope":{"agent_id":"a","project_id":"p"},"status":"archived"}`)
	if rec.Code != http.StatusOK {
		t.Errorf("legal archived transition got %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestIngestEventEndpoint(t *testing.T) {
	s, store := newTestServer(t)

	body := `{"event_type":"conversation.completed","scope":{"agent_id":"a","project_id":"p"},"source":{"source_type":"conversation","source_ref":"s/1"},"content":{"text":"一段值得记住的内容"}}`

	rec := doRequest(t, s, http.MethodPost, "/api/v1/events", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ingest status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		EventID          string `json:"event_id"`
		Status           string `json:"status"`
		ProcessingStatus string `json:"processing_status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if result.EventID == "" {
		t.Fatal("empty event_id")
	}
	if result.ProcessingStatus != "pending" {
		t.Errorf("processing status = %q, want pending", result.ProcessingStatus)
	}

	// The event should be persisted.
	if _, err := store.Events().Get(context.Background(), domain.ID(result.EventID)); err != nil {
		t.Errorf("event not persisted: %v", err)
	}
}

func TestIngestEventIdempotent(t *testing.T) {
	s, store := newTestServer(t)
	trigger := app.NewSummaryTrigger(store, app.NewSummaryService(&fakeModel{}, store, app.UUID),
		app.SummaryTriggerOptions{TokenThreshold: 100000, IdleAfter: time.Hour}, nil)
	s.WithSummaryTrigger(trigger)

	body := `{"event_type":"conversation.completed","scope":{"agent_id":"a","project_id":"p"},"source":{"source_type":"conversation","source_ref":"s/1"},"content":{"text":"一段值得记住的内容"}}`

	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(body))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Idempotency-Key", "idem-1")
	rec1 := httptest.NewRecorder()
	s.ServeHTTP(rec1, req1)

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Idempotency-Key", "idem-1")
	rec2 := httptest.NewRecorder()
	s.ServeHTTP(rec2, req2)

	var r1, r2 struct {
		EventID string `json:"event_id"`
	}
	_ = json.Unmarshal(rec1.Body.Bytes(), &r1)
	_ = json.Unmarshal(rec2.Body.Bytes(), &r2)
	if r1.EventID != r2.EventID {
		t.Errorf("idempotency violated: first=%s second=%s", r1.EventID, r2.EventID)
	}
	pending, err := store.SummaryPending().List(context.Background())
	if err != nil { t.Fatal(err) }
	if len(pending) != 1 || len(pending[0].Turns) != 1 {
		t.Fatalf("HTTP duplicate retry accumulated pending turns: %+v; want exactly one turn", pending)
	}
}
