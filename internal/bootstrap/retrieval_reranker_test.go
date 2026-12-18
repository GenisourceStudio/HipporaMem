package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/domainpolicy/builtin/project"
	policycontract "hippora/internal/domainpolicy/contract"
	"hippora/internal/domainpolicy/registry"
)

type recordingReranker struct{ called int }

func (r *recordingReranker) Rerank(_ context.Context, _ string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	r.called++
	out := make([]domain.MemoryID, 0, len(candidates))
	for _, m := range candidates {
		out = append(out, m.ID)
	}
	return out, nil
}

func TestOpenWiresOptionalRetrievalReranker(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	sessionDir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	policy, err := project.NewWorkspaceMapped(map[string]string{"/workspace/rerank": "project-rerank"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := &recordingReranker{}
	o, err := Open(ctx, Config{
		DatabasePath: filepath.Join(root, "core.db"), PiSessionDir: sessionDir,
		LLMBaseURL: "http://127.0.0.1:1", LLMToken: "t", LLMModel: "m",
		EmbeddingProvider: "lexvec",
		Policies:          []policycontract.Policy{policy},
		Routes:            []registry.Route{{PolicyName: "project_development", AgentID: "pi", WorkspacePath: "/workspace/rerank"}},
		RetrievalReranker: recorder,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if _, err := o.CreateMemory(ctx, coreapp.CreateMemoryInput{
		Type: "project_fact", Content: "rerank wiring fixture",
		Scope:      domain.Scope{Type: domain.ScopeProject, ID: "project-rerank"},
		Importance: 0.5, Confidence: 0.8, SourceRef: "test://rerank", IdempotencyKey: "rerank-fixture",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Recall(ctx, coreapp.RetrievalInput{Query: "rerank wiring fixture", VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "project-rerank"}}, TopK: 10}); err != nil {
		t.Fatal(err)
	}
	if recorder.called == 0 {
		t.Fatal("optional reranker was not called")
	}
}
