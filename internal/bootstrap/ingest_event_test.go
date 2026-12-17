package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"hippora/internal/application"
	"hippora/internal/core/domain"
	"hippora/internal/domainpolicy/builtin/project"
	policycontract "hippora/internal/domainpolicy/contract"
	"hippora/internal/domainpolicy/registry"
)

// TestOrchestratorIngestEvent proves the RUN-001/002 ingest seam runs the
// Core-backed extraction pipeline and produces a durable Memory in the scope.
func TestOrchestratorIngestEvent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]string{{"type": "text", "text": `{"candidates":[{"type":"decision","content":"We chose an explicit ingest seam for Core HTTP and MCP.","confidence":0.95,"importance":0.8}]}`}},
			"model":   "test-model", "stop_reason": "end_turn",
			"usage": map[string]int{"input_tokens": 10, "output_tokens": 20},
		})
	}))
	defer server.Close()

	root := t.TempDir()
	policy, err := project.NewWorkspaceMapped(map[string]string{"/workspace/ingest": "project-ingest"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := Open(context.Background(), Config{
		DatabasePath: filepath.Join(root, "core.db"),
		PiSessionDir: filepath.Join(root, "sessions"),
		LLMBaseURL:   server.URL, LLMToken: "test-token", LLMModel: "test-model",
		EmbeddingProvider:   "lexvec",
		Policies:            []policycontract.Policy{policy},
		Routes:              []registry.Route{{PolicyName: "project_development", AgentID: "pi", WorkspacePath: "/workspace/ingest"}},
		ExtractionMaxTokens: 512,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()

	result, err := o.IngestEvent(context.Background(), application.IngestEventInput{
		EventID: "event-ingest-1", AgentID: "pi", SessionID: "session-ingest-1",
		EventType: "message.user", Actor: "user", Content: "We chose an explicit ingest seam for Core HTTP and MCP.",
		SourceURI: "agent://pi/session/session-ingest-1", SourceRecordID: "event-ingest-1",
		Metadata: map[string]string{"workspace_path": "/workspace/ingest"},
	})
	if err != nil {
		t.Fatalf("IngestEvent: %v", err)
	}
	if result.Created != 1 || result.Status != "processed" {
		t.Fatalf("result = %+v", result)
	}

	memories, err := o.Search(context.Background(), domain.MemorySearchRequest{
		Query: "ingest seam", VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "project-ingest"}}, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(memories) != 1 || memories[0].Type != "decision" {
		t.Fatalf("memories = %+v", memories)
	}
	if len(memories[0].CanonicalSourceRefs()) == 0 {
		t.Fatal("ingested memory has no source ref")
	}
}
