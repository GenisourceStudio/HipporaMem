package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"hippora/internal/app"
	"hippora/internal/domain"
)

// fakeModel returns an empty extraction result (ingest enqueues a job; the
// worker is not run in these tests).
type fakeModel struct{}

func (f *fakeModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, app.Usage, error) {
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

// callTool dispatches a tools/call and returns the parsed text result (or the
// error).
func callTool(t *testing.T, srv *Server, out *strings.Builder, name string, args any) string {
	t.Helper()
	argBytes, _ := json.Marshal(args)
	req := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call",
		Params: mustJSON(toolCallParams{Name: name, Arguments: argBytes})}
	srv.handle(context.Background(), req)

	var resp rpcResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
		t.Fatalf("unmarshal response: %v (body=%q)", err, out.String())
	}
	if resp.Error != nil {
		t.Fatalf("tool %s error: %+v", name, resp.Error)
	}
	m := resp.Result.(map[string]any)
	content := m["content"].([]any)
	c0 := content[0].(map[string]any)
	return c0["text"].(string)
}

func TestMCPSearchMemories(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	ingest := app.NewIngestService(store, &fakeModel{}, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	_, err := memories.Create(ctx, app.CreateMemoryInput{
		Scope:           app.Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "项目使用 SQLite 数据库",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)
	txt := callTool(t, srv, &out, "hippora_search_memories", map[string]any{
		"query": "SQLite",
		"scope": map[string]string{"agent_id": "a", "project_id": "p"},
	})

	var bundle domain.ContextBundle
	if err := json.Unmarshal([]byte(txt), &bundle); err != nil {
		t.Fatalf("unmarshal bundle: %v", err)
	}
	if len(bundle.Items) == 0 {
		t.Error("search_memories returned no items")
	}
}

func TestMCPBuildContext(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	ingest := app.NewIngestService(store, &fakeModel{}, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	_, err := memories.Create(ctx, app.CreateMemoryInput{
		Scope:           app.Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "数据库方案",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)
	txt := callTool(t, srv, &out, "hippora_build_context", map[string]any{
		"task":         "数据库",
		"scope":        map[string]string{"agent_id": "a", "project_id": "p"},
		"token_budget": 100,
	})

	var bundle domain.ContextBundle
	if err := json.Unmarshal([]byte(txt), &bundle); err != nil {
		t.Fatalf("unmarshal bundle: %v", err)
	}
	if bundle.Meta.TokenBudget != 100 {
		t.Errorf("token budget = %d, want 100", bundle.Meta.TokenBudget)
	}
}

func TestMCPCreateMemory(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	ingest := app.NewIngestService(store, &fakeModel{}, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)
	txt := callTool(t, srv, &out, "hippora_create_memory", map[string]any{
		"scope":            map[string]string{"agent_id": "a", "project_id": "p"},
		"cognitive_type":   "semantic",
		"content_category": "project_fact",
		"content":          "MCP 创建的记忆",
		"confidence":       0.9,
		"importance":       0.8,
	})

	var mem domain.Memory
	if err := json.Unmarshal([]byte(txt), &mem); err != nil {
		t.Fatalf("unmarshal memory: %v", err)
	}
	if mem.ID == "" {
		t.Fatal("create_memory returned empty id")
	}
	if _, err := store.Memories().Get(ctx, mem.ID); err != nil {
		t.Errorf("memory not persisted: %v", err)
	}
}

func TestMCPIngestEvent(t *testing.T) {
	store := openTestStore(t)
	ingest := app.NewIngestService(store, &fakeModel{}, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)
	txt := callTool(t, srv, &out, "hippora_ingest_event", map[string]any{
		"event_type": "conversation.completed",
		"scope":      map[string]string{"agent_id": "a", "project_id": "p"},
		"source":     map[string]string{"source_type": "conversation", "source_ref": "s/1"},
		"content":    map[string]string{"text": "一段值得记住的内容"},
	})

	var result app.IngestResult
	if err := json.Unmarshal([]byte(txt), &result); err != nil {
		t.Fatalf("unmarshal ingest result: %v", err)
	}
	if result.EventID == "" || result.ProcessingStatus != "pending" {
		t.Errorf("ingest result = %+v, want event_id + pending", result)
	}
}
