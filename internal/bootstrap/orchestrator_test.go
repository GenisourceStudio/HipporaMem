package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"hippora/internal/core/domain"
	coreapp "hippora/internal/core/application"
	"hippora/internal/domainpolicy/builtin/project"
	policycontract "hippora/internal/domainpolicy/contract"
	"hippora/internal/domainpolicy/registry"
)

func TestOrchestratorComposesPiToCorePipeline(t *testing.T) {
	var extractionCalls atomic.Int32
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Method!=http.MethodPost || r.URL.Path!="/v1/messages" {
			http.Error(w,"unexpected path",http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization")!="Bearer test-token" {
			http.Error(w,"unauthorized",http.StatusUnauthorized)
			return
		}
		var request struct {
			System string `json:"system"`
			Messages []struct {
				Role string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err:=json.NewDecoder(r.Body).Decode(&request);err!=nil {
			http.Error(w,"bad request",http.StatusBadRequest)
			return
		}
		if !strings.Contains(request.System,"project-development") {
			http.Error(w,"missing policy guidance",http.StatusBadRequest)
			return
		}
		if len(request.Messages)!=1 || request.Messages[0].Role!="user" {
			http.Error(w,"missing event payload",http.StatusBadRequest)
			return
		}
		extractionCalls.Add(1)
		w.Header().Set("Content-Type","application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content":[]map[string]string{{"type":"text","text":`{"candidates":[{"type":"decision","content":"Use a separate bootstrap composition root for local Agent pipelines.","confidence":0.98,"importance":0.88}]}`}},
			"model":"test-model",
			"stop_reason":"end_turn",
			"usage":map[string]int{"input_tokens":100,"output_tokens":40},
		})
	}))
	defer server.Close()

	root:=t.TempDir()
	sessionDir:=filepath.Join(root,"pi-sessions")
	if err:=os.MkdirAll(sessionDir,0o700);err!=nil { t.Fatal(err) }
	sessionPath:=filepath.Join(sessionDir,"session.jsonl")
	header,_:=json.Marshal(map[string]any{
		"type":"session","version":3,"id":"bootstrap-session",
		"timestamp":"2026-12-10T08:00:00Z","cwd":"/workspace/bootstrap-project",
	})
	entry,_:=json.Marshal(map[string]any{
		"type":"message","id":"message-1","parentId":nil,
		"timestamp":"2026-12-10T08:01:00Z",
		"message":map[string]any{"role":"user","content":"Let's choose a separate bootstrap composition root."},
	})
	session:=append(append(append([]byte{},header...),'\n'),entry...)
	session=append(session,'\n')
	if err:=os.WriteFile(sessionPath,session,0o600);err!=nil { t.Fatal(err) }

	policy,err:=project.NewWorkspaceMapped(map[string]string{
		"/workspace/bootstrap-project":"project-bootstrap",
	})
	if err!=nil { t.Fatal(err) }

	orchestrator,err:=Open(context.Background(),Config{
		DatabasePath:filepath.Join(root,"hippora.db"),
		PiSessionDir:sessionDir,
		LLMBaseURL:server.URL,
		LLMToken:"test-token",
		LLMModel:"test-model",
		EmbeddingProvider:"lexvec",
		Policies:[]policycontract.Policy{policy},
		Routes:[]registry.Route{{
			PolicyName:"project_development",
			AgentID:"pi",
			WorkspacePath:"/workspace/bootstrap-project",
		}},
		ExtractionMaxTokens:512,
	})
	if err!=nil { t.Fatalf("open local Orchestrator: %v",err) }

	results,err:=orchestrator.Sync(context.Background())
	if err!=nil { t.Fatalf("sync Pi sessions: %v",err) }
	if len(results)!=1 || results[0].Result.EventsProcessed!=1 {
		t.Fatalf("unexpected Orchestrator sync result: %+v",results)
	}
	memories,err:=orchestrator.Search(context.Background(),domain.MemorySearchRequest{
		Query:"bootstrap composition root",
		VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-bootstrap"}},
		Limit:10,
	})
	if err!=nil { t.Fatalf("search through Orchestrator: %v",err) }
	if len(memories)!=1 || memories[0].Type!="decision" {
		t.Fatalf("unexpected Core memory result: %+v",memories)
	}
	recalled,err:=orchestrator.Recall(context.Background(),coreapp.RetrievalInput{
		Query:"bootstrap composition root",
		VisibleScopes:[]domain.Scope{{Type:domain.ScopeProject,ID:"project-bootstrap"}},
		TopK:10,
	})
	if err!=nil { t.Fatalf("multi-route Recall: %v",err) }
	if len(recalled.Items)!=1 || recalled.Items[0].Memory.ID!=memories[0].ID {
		t.Fatalf("unexpected multi-route Recall results: %+v",recalled.Items)
	}
	matchedRoutes := recalled.Items[0].MatchedRoutes
	hasFTS5, hasVector := false, false
	for _, route := range matchedRoutes {
		switch route {
		case "fts5":
			hasFTS5 = true
		case "vector":
			hasVector = true
		}
	}
	if !hasFTS5 || !hasVector {
		t.Fatalf("Recall should fuse FTS5 and Vector routes (metadata routes may also match): %+v", matchedRoutes)
	}
	rebuild,err:=orchestrator.RebuildVectorIndex(context.Background(),10)
	if err!=nil { t.Fatalf("idempotent vector rebuild: %v",err) }
	if rebuild.Scanned!=1 || rebuild.Indexed!=0 || rebuild.SkippedCurrentOrStale!=1 {
		t.Fatalf("unexpected vector rebuild status: %+v",rebuild)
	}
	if extractionCalls.Load()!=1 { t.Fatalf("LLM extraction calls = %d, want 1",extractionCalls.Load()) }

	if err:=orchestrator.Close();err!=nil { t.Fatalf("close Orchestrator: %v",err) }
	if err:=orchestrator.Close();err!=nil { t.Fatalf("second close should be idempotent: %v",err) }
	if _,err:=orchestrator.Search(context.Background(),domain.MemorySearchRequest{});err==nil {
		t.Fatal("Search after Close should fail")
	}
}

func TestOpenRejectsIncompleteCompositionConfig(t *testing.T) {
	tests:=map[string]Config{
		"missing-database":{LLMBaseURL:"http://127.0.0.1",LLMToken:"token",LLMModel:"model"},
		"missing-LLM":{DatabasePath:filepath.Join(t.TempDir(),"unused.db")},
		"missing-policy-route":{DatabasePath:filepath.Join(t.TempDir(),"unused.db"),LLMBaseURL:"http://127.0.0.1",LLMToken:"token",LLMModel:"model"},
	}
	for name,config:=range tests {
		t.Run(name,func(t *testing.T){
			if _,err:=Open(context.Background(),config);err==nil { t.Fatal("incomplete config should be rejected") }
		})
	}
}

func TestOpenRejectsNegativeExtractionCandidateLimit(t *testing.T) {
	policy, err := project.New("project-negative-candidates")
	if err != nil {
		t.Fatal(err)
	}
	config := Config{
		DatabasePath: filepath.Join(t.TempDir(), "unused.db"),
		LLMBaseURL:   "http://127.0.0.1", LLMToken: "not-a-secret", LLMModel: "model",
		Policies:                []policycontract.Policy{policy},
		Routes:                  []registry.Route{{PolicyName: "project_development", AgentID: "pi"}},
		ExtractionMaxCandidates: -1,
	}
	if _, err := Open(context.Background(), config); err == nil || !strings.Contains(err.Error(), "maximum candidates") {
		t.Fatalf("negative extraction candidate limit should fail before opening storage: %v", err)
	}
}
