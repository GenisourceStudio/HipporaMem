package mcp

import (
	"context"
	"time"
	"encoding/json"
	"strings"
	"testing"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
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

func TestMCPNotificationsDoNotReceiveResponses(t *testing.T) {
	store := openTestStore(t)
	srv := New(
		app.NewIngestService(store, nil, app.UUID, nil, nil),
		app.NewRetrievalService(store, nil, nil),
		app.NewMemoryService(store, app.UUID, nil),
		strings.NewReader(""),
		&strings.Builder{},
	)
	var out strings.Builder
	srv.out = &out

	srv.handle(context.Background(), rpcRequest{
		JSONRPC: "2.0",
		Method: "notifications/initialized",
	})
	if out.Len() != 0 {
		t.Fatalf("notification produced a response: %q", out.String())
	}

	srv.handle(context.Background(), rpcRequest{
		JSONRPC: "2.0",
		Method: "notifications/cancelled",
	})
	if out.Len() != 0 {
		t.Fatalf("notification produced a response: %q", out.String())
	}
}

func TestMCPPing(t *testing.T) {
	store := openTestStore(t)
	var out strings.Builder
	srv := New(
		app.NewIngestService(store, nil, app.UUID, nil, nil),
		app.NewRetrievalService(store, nil, nil),
		app.NewMemoryService(store, app.UUID, nil),
		strings.NewReader(""),
		&out,
	)
	srv.handle(context.Background(), rpcRequest{
		JSONRPC: "2.0",
		ID: json.RawMessage(`7`),
		Method: "ping",
	})

	var resp rpcResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
		t.Fatalf("unmarshal ping response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("ping returned error: %+v", resp.Error)
	}
	if string(resp.ID) != "7" {
		t.Fatalf("ping response id = %s, want 7", resp.ID)
	}
	if _, ok := resp.Result.(map[string]any); !ok {
		t.Fatalf("ping result = %#v, want object", resp.Result)
	}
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


type mcpTestModel struct{}

func (mcpTestModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, app.Usage, error) {
	return &domain.ExtractionResult{Candidates: []domain.Candidate{{
		Content:         "MCP ingestion is processed asynchronously.",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.9,
		Importance:      0.8,
		Evidence:        domain.Evidence{SourceRef: "mcp/session/1", Span: "processed asynchronously"},
	}}}, app.Usage{Model: "test"}, nil
}
func (mcpTestModel) Compare(ctx context.Context, candidate, existing string) (domain.ResolutionKind, app.Usage, error) {
	return domain.ResolutionUnrelated, app.Usage{}, nil
}
func (mcpTestModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, app.Usage, error) {
	return nil, app.Usage{}, nil
}
func (mcpTestModel) Answer(ctx context.Context, question string, contexts []string) (string, app.Usage, error) {
	return "", app.Usage{}, nil
}
func (mcpTestModel) Judge(ctx context.Context, question, reference, predicted string) (bool, app.Usage, error) {
	return false, app.Usage{}, nil
}
func (mcpTestModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return "", nil
}

func TestMCPIngestIsProcessedByBackgroundWorker(t *testing.T) {
	store := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	model := mcpTestModel{}
	ingest := app.NewIngestService(store, model, app.UUID, nil, nil)
	retrieval := app.NewRetrievalService(store, nil, nil)
	memories := app.NewMemoryService(store, app.UUID, nil)
	worker := app.NewWorker(store, ingest, nil, app.WorkerOptions{
		PollInterval: 10 * time.Millisecond,
		LeaseTTL:     time.Second,
	}).WithSummaryService(app.NewSummaryService(model, store, app.UUID))
	go worker.Run(ctx)

	server := New(ingest, retrieval, memories, strings.NewReader(""), &strings.Builder{})
	args, _ := json.Marshal(map[string]any{
		"event_type": "conversation.completed",
		"scope":      app.Scope{AgentID: "agent-a", ProjectID: "project-a"},
		"source":     app.SourceInput{SourceType: "conversation", SourceRef: "mcp/session/1"},
		"content":    app.ContentInput{Text: "Please remember this MCP event."},
	})
	result, err := server.dispatch(ctx, "hippora_ingest_event", args)
	if err != nil {
		t.Fatalf("MCP ingest: %v", err)
	}
	accepted, ok := result.(*app.IngestResult)
	if !ok {
		t.Fatalf("MCP ingest result type = %T", result)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		event, err := store.Events().Get(ctx, domain.ID(accepted.EventID))
		if err == nil && event.ProcessingStatus == "processed" {
			found, searchErr := store.Memories().Search(ctx, "asynchronously", domain.SearchFilter{
				AgentID: "agent-a", ProjectID: "project-a",
			}, 10)
			if searchErr != nil {
				t.Fatalf("search created memory: %v", searchErr)
			}
			if len(found) != 1 {
				t.Fatalf("created memory count = %d, want 1", len(found))
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("MCP event remained pending; background worker did not process it")
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
