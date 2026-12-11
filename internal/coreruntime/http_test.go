package coreruntime

import (
	"context"
	"encoding/json"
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

func TestValidateHTTPConfigFailsClosed(t *testing.T) {
	if err := ValidateHTTPConfig(false, "127.0.0.1:8788", "core.db", "agents.json"); err == nil {
		t.Fatal("disabled Core runtime must be rejected")
	}
	if err := ValidateHTTPConfig(true, "127.0.0.1:8788", "core.db", ""); err == nil {
		t.Fatal("missing credential registry must be rejected")
	}
	if err := ValidateHTTPConfig(true, "127.0.0.1:8788", "core.db", "agents.json"); err != nil {
		t.Fatalf("valid Core HTTP config rejected: %v", err)
	}
}

func TestOpenHTTPValidatesRegistryBeforeOpeningDatabase(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "must-not-exist.db")
	_, _, err := OpenHTTP(context.Background(), dbPath, filepath.Join(root, "missing-agents.json"), slog.Default())
	if err == nil {
		t.Fatal("missing credential registry must abort Core HTTP startup")
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("database should not be opened before credential validation; stat err=%v", statErr)
	}
}

func TestOpenHTTPRequiresBearerAndAppliesCredentialScopes(t *testing.T) {
	root := t.TempDir()
	secureDir := filepath.Join(root, "credentials")
	if err := os.Mkdir(secureDir, 0o700); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(secureDir, "agents.json")
	personalScope := domain.Scope{Type: domain.ScopePersonal}
	projectScope := domain.Scope{Type: domain.ScopeProject, ID: "project-a"}
	token, err := httpapi.ProvisionCredential(registry, "integration-agent",
		[]domain.Scope{personalScope}, []domain.Scope{personalScope})
	if err != nil {
		t.Fatalf("provision personal credential: %v", err)
	}
	projectToken, err := httpapi.ProvisionCredential(registry, "project-agent",
		[]domain.Scope{projectScope}, nil)
	if err != nil {
		t.Fatalf("provision project credential: %v", err)
	}
	handler, closeRuntime, err := OpenHTTP(context.Background(), filepath.Join(root, "core.db"), registry, slog.Default())
	if err != nil {
		t.Fatalf("open HTTP runtime: %v", err)
	}
	defer closeRuntime()

	request := httptest.NewRequest(http.MethodPost, "/api/v2/recall", strings.NewReader(`{"query":"test"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status=%d, want 401 body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v2/recall", strings.NewReader(`{"query":"test"}`))
	request.Header.Set("Authorization", "Bearer invalid-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status=%d, want 401 body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v2/recall", strings.NewReader(`{"query":"test"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("valid token status=%d, want 200 body=%s", response.Code, response.Body.String())
	}

	// Persist a personal memory with the personal-only credential, then verify
	// that a different credential granted only project-a cannot retrieve it.
	createRequest := httptest.NewRequest(http.MethodPost, "/api/v2/memories",
		strings.NewReader(`{"type":"fact","content":"personal scope isolation marker","scope":{"type":"personal"},"importance":0.5,"confidence":1}`))
	createRequest.Header.Set("Authorization", "Bearer "+token)
	createRequest.Header.Set("Idempotency-Key", "create-personal-isolation-marker")
	createResponse := httptest.NewRecorder()
	handler.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create personal memory status=%d, want 201 body=%s", createResponse.Code, createResponse.Body.String())
	}

	projectRecall := httptest.NewRequest(http.MethodPost, "/api/v2/recall",
		strings.NewReader(`{"query":"personal scope isolation marker"}`))
	projectRecall.Header.Set("Authorization", "Bearer "+projectToken)
	projectResponse := httptest.NewRecorder()
	handler.ServeHTTP(projectResponse, projectRecall)
	if projectResponse.Code != http.StatusOK {
		t.Fatalf("project-only recall status=%d, want 200 body=%s", projectResponse.Code, projectResponse.Body.String())
	}
	var recallBody struct {
		Items []json.RawMessage
	}
	if err := json.Unmarshal(projectResponse.Body.Bytes(), &recallBody); err != nil {
		t.Fatalf("decode project-only recall response: %v", err)
	}
	if len(recallBody.Items) != 0 {
		t.Fatalf("project-only credential retrieved %d personal memories, want 0", len(recallBody.Items))
	}

	if err := closeRuntime(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
}
