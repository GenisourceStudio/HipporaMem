package coreruntime

import (
	"context"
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
	token, err := httpapi.ProvisionCredential(registry, "integration-agent",
		[]domain.Scope{{Type: domain.ScopePersonal}}, nil)
	if err != nil {
		t.Fatalf("provision credential: %v", err)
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

	if err := closeRuntime(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
}
