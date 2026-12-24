package coreruntime

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

type fakeReranker struct{ called int }

func (f *fakeReranker) Rerank(_ context.Context, _ string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	f.called++
	out := make([]domain.MemoryID, 0, len(candidates))
	for _, m := range candidates {
		out = append(out, m.ID)
	}
	return out, nil
}

func TestOpenHTTPWithOptionsAppliesReranker(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "credentials")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(dir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "rerank-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeReranker{}
	handler, closeRuntime, err := OpenHTTPWithOptions(context.Background(), filepath.Join(root, "core.db"), registry,
		slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Reranker: fake})
	if err != nil {
		t.Fatal(err)
	}
	defer closeRuntime()
	// create a memory through the HTTP API then recall it (reranker must run)
	create := httptest.NewRequest(http.MethodPost, "/api/v2/memories",
		strings.NewReader(`{"type":"fact","content":"reranker wiring marker","scope":{"type":"personal"},"importance":0.5,"confidence":1}`))
	create.Header.Set("Authorization", "Bearer "+token)
	create.Header.Set("Idempotency-Key", "reranker-wiring-marker")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, create)
	if w.Code != 201 {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body.String())
	}
	recall := httptest.NewRequest(http.MethodPost, "/api/v2/recall", strings.NewReader(`{"query":"reranker wiring marker"}`))
	recall.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, recall)
	if w.Code != 200 {
		t.Fatalf("recall status=%d body=%s", w.Code, w.Body.String())
	}
	if fake.called == 0 {
		t.Fatal("configured reranker was not called")
	}
}
