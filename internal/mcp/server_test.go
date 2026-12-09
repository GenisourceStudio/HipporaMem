package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
)

func openTestStore(t *testing.T) *sqlite.Store {
	t.Helper()
	s, err := sqlite.Open(context.Background(), t.TempDir()+"/t.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestMCPServerToolsList(t *testing.T) {
	store := openTestStore(t)
	ingest := app.NewIngestService(store, nil, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)

	ctx := context.Background()

	// Simulate a tools/list request.
	req := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/list"}
	srv.handle(ctx, req)

	var resp rpcResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
		t.Fatalf("unmarshal response: %v (body=%q)", err, out.String())
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestMCPGetMemoryRoundTrip(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	ingest := app.NewIngestService(store, nil, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	m, err := memories.Create(ctx, app.CreateMemoryInput{
		Scope:           app.Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "测试记忆",
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)

	args, _ := json.Marshal(map[string]any{"memory_id": m.ID.String(), "scope": app.Scope{AgentID: "a", ProjectID: "p"}})
	req := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call",
		Params: mustJSON(toolCallParams{Name: "hippora_get_memory", Arguments: args})}
	srv.handle(ctx, req)

	var resp rpcResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestMCPDeleteExcludesFromSearch(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	ingest := app.NewIngestService(store, nil, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	m, err := memories.Create(ctx, app.CreateMemoryInput{
		Scope:           app.Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "需要删除的记忆内容",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)

	args, _ := json.Marshal(map[string]any{"memory_id": m.ID.String(), "scope": app.Scope{AgentID: "a", ProjectID: "p"}})
	req := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call",
		Params: mustJSON(toolCallParams{Name: "hippora_delete_memory", Arguments: args})}
	srv.handle(ctx, req)

	// Verify deleted memory is not returned by search.
	res, err := retrieval.Search(ctx, app.SearchInput{Query: "删除的记忆", Scope: app.Scope{AgentID: "a", ProjectID: "p"}})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, item := range res.Bundle.Items {
		if item.MemoryID == m.ID.String() {
			t.Errorf("deleted memory still returned in search")
		}
	}
}


func TestMCPGetPrivateMemoryEnforcesAgentScope(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	ingest := app.NewIngestService(store, nil, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)

	m, err := memories.Create(ctx, app.CreateMemoryInput{
		Scope:           app.Scope{Type: "agent_private", AgentID: "agent-a"},
		CognitiveType:   "semantic",
		ContentCategory: "note",
		Content:         "private for agent a",
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}

	var out strings.Builder
	srv := New(ingest, retrieval, memories, strings.NewReader(""), &out)
	args, _ := json.Marshal(map[string]any{
		"memory_id": m.ID.String(),
		"scope":     app.Scope{AgentID: "agent-b"},
	})
	req := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call",
		Params: mustJSON(toolCallParams{Name: "hippora_get_memory", Arguments: args})}
	srv.handle(ctx, req)

	var resp rpcResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Error == nil {
		t.Fatal("expected out-of-scope private memory request to fail")
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
