// Package mcp implements a minimal MCP (Model Context Protocol) server over
// stdio that exposes Hippora's memory tools. It is a thin protocol adapter:
// every tool delegates to the same application services as the HTTP API, so no
// business logic is duplicated (docs 13 §3, §10).
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"hippora/internal/app"
	"hippora/internal/domain"
)

// Server is a minimal JSON-RPC 2.0 MCP server over stdio.
type Server struct {
	ingest    *app.IngestService
	retrieval *app.RetrievalService
	memories  *app.MemoryService
	in        *bufio.Reader
	out       io.Writer
}

// New builds an MCP Server reading from in and writing to out.
func New(ingest *app.IngestService, retrieval *app.RetrievalService, memories *app.MemoryService, in io.Reader, out io.Writer) *Server {
	return &Server{
		ingest:    ingest,
		retrieval: retrieval,
		memories:  memories,
		in:        bufio.NewReader(in),
		out:       out,
	}
}

// rpcRequest is a JSON-RPC 2.0 request.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// rpcResponse is a JSON-RPC 2.0 response.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// tool is an MCP tool definition.
type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Serve reads requests line-by-line and dispatches MCP methods until EOF.
func (s *Server) Serve(ctx context.Context) error {
	for {
		line, err := s.in.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}
		s.handle(ctx, req)
	}
}

func (s *Server) handle(ctx context.Context, req rpcRequest) {
	switch req.Method {
	case "initialize":
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "hippora", "version": "0.1.0"},
		}})
	case "tools/list":
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": s.tools()}})
	case "tools/call":
		s.handleToolCall(ctx, req)
	default:
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
	}
}

func (s *Server) write(resp rpcResponse) {
	b, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = s.out.Write(append(b, '\n'))
}

func (s *Server) tools() []tool {
	return []tool{
		{Name: "hippora_ingest_event", Description: "Submit an agent event for memory formation.", InputSchema: map[string]any{"type": "object"}},
		{Name: "hippora_create_memory", Description: "Explicitly create a memory.", InputSchema: map[string]any{"type": "object"}},
		{Name: "hippora_search_memories", Description: "Search memories.", InputSchema: map[string]any{"type": "object"}},
		{
			Name:        "hippora_get_memory",
			Description: "Get a memory by id when it is visible in the supplied agent/project scope.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"memory_id": map[string]any{"type": "string"},
					"scope":     scopeInputSchema(),
				},
				"required": []string{"memory_id", "scope"},
			},
		},
		{
			Name:        "hippora_delete_memory",
			Description: "Delete a memory (logical delete) when it is visible in the supplied agent/project scope.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"memory_id": map[string]any{"type": "string"},
					"scope":     scopeInputSchema(),
				},
				"required": []string{"memory_id", "scope"},
			},
		},
		{Name: "hippora_build_context", Description: "Build a context bundle from a task.", InputSchema: map[string]any{"type": "object"}},
	}
}

func scopeInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"type":       map[string]any{"type": "string", "enum": []string{"personal", "project", "agent_private"}},
			"agent_id":   map[string]any{"type": "string"},
			"project_id": map[string]any{"type": "string"},
		},
	}
}

// toolCallParams is the JSON-RPC params for tools/call.
type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *Server) handleToolCall(ctx context.Context, req rpcRequest) {
	var params toolCallParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}})
		return
	}

	result, err := s.dispatch(ctx, params.Name, params.Arguments)
	if err != nil {
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32000, Message: err.Error()}})
		return
	}

	// MCP tool result wraps content as text.
	text, _ := json.Marshal(result)
	s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(text)}},
	}})
}

func (s *Server) dispatch(ctx context.Context, name string, args json.RawMessage) (any, error) {
	switch name {
	case "hippora_get_memory":
		var a struct {
			MemoryID string    `json:"memory_id"`
			Scope    app.Scope `json:"scope"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.MemoryID == "" {
			return nil, fmt.Errorf("memory_id is required")
		}
		return s.memories.GetScoped(ctx, domain.ID(a.MemoryID), a.Scope)

	case "hippora_delete_memory":
		var a struct {
			MemoryID string    `json:"memory_id"`
			Scope    app.Scope `json:"scope"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.MemoryID == "" {
			return nil, fmt.Errorf("memory_id is required")
		}
		if err := s.memories.DeleteScoped(ctx, domain.ID(a.MemoryID), a.Scope); err != nil {
			return nil, err
		}
		return map[string]string{"status": "deleted"}, nil

	case "hippora_search_memories":
		var a struct {
			Query string    `json:"query"`
			Scope app.Scope `json:"scope"`
			TopK  int       `json:"top_k"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		out, err := s.retrieval.Search(ctx, app.SearchInput{Query: a.Query, Scope: a.Scope, TopK: a.TopK})
		if err != nil {
			return nil, err
		}
		return out.Bundle, nil

	case "hippora_build_context":
		var a struct {
			Task        string    `json:"task"`
			Scope       app.Scope `json:"scope"`
			TokenBudget int       `json:"token_budget"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		out, err := s.retrieval.Search(ctx, app.SearchInput{Query: a.Task, Scope: a.Scope, TopK: 20, TokenBudget: a.TokenBudget})
		if err != nil {
			return nil, err
		}
		return out.Bundle, nil

	case "hippora_create_memory":
		var a struct {
			Scope           app.Scope `json:"scope"`
			CognitiveType   string    `json:"cognitive_type"`
			ContentCategory string    `json:"content_category"`
			Content         string    `json:"content"`
			Confidence      float64   `json:"confidence"`
			Importance      float64   `json:"importance"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		return s.memories.Create(ctx, app.CreateMemoryInput{
			Scope:           a.Scope,
			CognitiveType:   domain.CognitiveType(a.CognitiveType),
			ContentCategory: domain.ContentCategory(a.ContentCategory),
			Content:         a.Content,
			Confidence:      a.Confidence,
			Importance:      a.Importance,
		})

	case "hippora_ingest_event":
		var a struct {
			EventType string           `json:"event_type"`
			Scope     app.Scope        `json:"scope"`
			Source    app.SourceInput  `json:"source"`
			Content   app.ContentInput `json:"content"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		return s.ingest.Ingest(ctx, app.IngestInput{
			EventType: a.EventType,
			Scope:     a.Scope,
			Source:    a.Source,
			Content:   a.Content,
		})

	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}
