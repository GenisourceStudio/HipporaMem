package mcp

import (
	"context"
	"encoding/json"
	"time"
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

func TestMCPToolsExposeCompleteInputSchemas(t *testing.T) {
	store := openTestStore(t)
	srv := New(
		app.NewIngestService(store, &fakeModel{}, app.UUID, nil, nil),
		app.NewRetrievalService(store, nil, nil),
		app.NewMemoryService(store, app.UUID, nil),
		strings.NewReader(""),
		&strings.Builder{},
	)

	want := map[string][]string{
		"hippora_ingest_event": {"event_type", "scope", "source", "content", "idempotency_key"},
		"hippora_create_memory": {"scope", "cognitive_type", "content_category", "content", "confidence", "importance"},
		"hippora_search_memories": {"query", "scope", "top_k"},
		"hippora_build_context": {"task", "scope", "token_budget"},
	}
	for _, item := range srv.tools() {
		required, ok := want[item.Name]
		if !ok {
			continue
		}
		properties, ok := item.InputSchema["properties"].(map[string]any)
		if !ok {
			t.Fatalf("%s has no properties schema", item.Name)
		}
		for _, name := range required {
			if _, exists := properties[name]; !exists {
				t.Errorf("%s schema is missing property %q", item.Name, name)
			}
		}
		if got, ok := item.InputSchema["required"].([]string); !ok || len(got) == 0 {
			t.Errorf("%s schema has no required fields", item.Name)
		}
		delete(want, item.Name)
	}
	for name := range want {
		t.Errorf("tool %s was not registered", name)
	}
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

func TestMCPIngestIdempotencyKey(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	ingest := app.NewIngestService(store, &fakeModel{}, app.UUID, nil, nil)
	trigger := app.NewSummaryTrigger(store, app.NewSummaryService(&fakeModel{}, store, app.UUID),
		app.SummaryTriggerOptions{TokenThreshold: 100000, IdleAfter: time.Hour}, nil)
	srv := New(
		ingest,
		app.NewRetrievalService(store, nil, nil),
		app.NewMemoryService(store, app.UUID, nil),
		strings.NewReader(""),
		&strings.Builder{},
	).WithSummaryTrigger(trigger)
	args := map[string]any{
		"event_type": "conversation.completed",
		"scope": map[string]string{"agent_id": "agent-a", "project_id": "project-a"},
		"source": map[string]string{"source_type": "conversation", "source_ref": "session/idem"},
		"content": map[string]string{"text": "MCP clients can retry this event safely."},
		"idempotency_key": "mcp-retry-key",
	}
	first, err := srv.dispatch(ctx, "hippora_ingest_event", mustJSON(args))
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	second, err := srv.dispatch(ctx, "hippora_ingest_event", mustJSON(args))
	if err != nil {
		t.Fatalf("retry ingest: %v", err)
	}
	firstResult := first.(*app.IngestResult)
	secondResult := second.(*app.IngestResult)
	if firstResult.EventID != secondResult.EventID {
		t.Fatalf("retry event id = %q, want %q", secondResult.EventID, firstResult.EventID)
	}
	var events, jobs int
	if err := store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE idempotency_key = ?", "mcp-retry-key").Scan(&events); err != nil {
		t.Fatal(err)
	}
	if err := store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE job_type = ?", app.JobTypeFormation).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if events != 1 || jobs != 1 {
		t.Fatalf("retry created events=%d jobs=%d; want 1 each", events, jobs)
	}
	pending, err := store.SummaryPending().List(ctx)
	if err != nil { t.Fatal(err) }
	if len(pending) != 1 || len(pending[0].Turns) != 1 {
		t.Fatalf("MCP duplicate retry accumulated pending turns: %+v; want exactly one turn", pending)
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
