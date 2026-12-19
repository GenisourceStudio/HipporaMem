package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	agentruntime "hippora/internal/agent/runtime"
	appapi "hippora/internal/application"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	"hippora/internal/httpapi"
)

func coreMCPInitializedMessages() []string {
	return []string{
		`{"jsonrpc":"2.0","id":90,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
	}
}

type coreAPIFake struct {
	recallInput coreapp.RetrievalInput
	created coreapp.CreateMemoryInput
	memory domain.Memory
	deleted bool
	updated bool
	archived bool
	restored bool
}

func (f *coreAPIFake) CreateMemory(_ context.Context, input coreapp.CreateMemoryInput) (coreapp.MemoryResult, error) {
	f.created = input
	f.memory = domain.Memory{ID: "created", Type: input.Type, Content: input.Content, Scope: input.Scope, Status: domain.MemoryActive}
	return coreapp.MemoryResult{Memory: f.memory}, nil
}
func (f *coreAPIFake) GetMemory(_ context.Context, id domain.MemoryID) (domain.Memory, error) {
	if f.memory.ID != id { return domain.Memory{}, ports.ErrNotFound }
	return f.memory, nil
}
func (f *coreAPIFake) UpdateMemory(_ context.Context, id domain.MemoryID, input coreapp.UpdateMemoryInput) (coreapp.MemoryResult, error) {
	if f.memory.ID != id { return coreapp.MemoryResult{}, ports.ErrNotFound }
	if input.Content != nil { f.memory.Content = *input.Content }
	if input.Type != nil { f.memory.Type = *input.Type }
	f.updated = true
	return coreapp.MemoryResult{Memory:f.memory}, nil
}
func (f *coreAPIFake) ArchiveMemory(_ context.Context, id domain.MemoryID, _ string) (coreapp.MemoryResult, error) {
	if f.memory.ID != id { return coreapp.MemoryResult{}, ports.ErrNotFound }
	f.memory.Status = domain.MemoryArchived
	f.archived = true
	return coreapp.MemoryResult{Memory:f.memory}, nil
}
func (f *coreAPIFake) RestoreMemory(_ context.Context, id domain.MemoryID, _ string) (coreapp.MemoryResult, error) {
	if f.memory.ID != id { return coreapp.MemoryResult{}, ports.ErrNotFound }
	f.memory.Status = domain.MemoryActive
	f.restored = true
	return coreapp.MemoryResult{Memory:f.memory}, nil
}
func (f *coreAPIFake) DeleteMemory(_ context.Context, _ domain.MemoryID, _ string) (coreapp.MemoryResult, error) {
	f.deleted = true
	return coreapp.MemoryResult{Memory: f.memory}, nil
}
func (f *coreAPIFake) IngestEvent(_ context.Context, _ appapi.IngestEventInput) (appapi.IngestEventResult, error) {
	return appapi.IngestEventResult{Status: "processed"}, nil
}
func (f *coreAPIFake) Recall(_ context.Context, input coreapp.RetrievalInput) (coreapp.RetrievalResult, error) {
	f.recallInput = input
	return coreapp.RetrievalResult{}, nil
}
func (f *coreAPIFake) Sync(context.Context) ([]agentruntime.SessionSyncResult, error) {
	return nil, nil
}

func TestCoreMCPUsesCredentialGrantsForRecallAndWrites(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	if err := os.Chmod(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "mcp-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }
	api := &coreAPIFake{}
	server := NewCore(api, authorizer, token, nil, os.Stdout)

	principal, err := server.principal(context.Background())
	if err != nil { t.Fatalf("resolve principal: %v", err) }
	if principal.Subject != "mcp-agent" || !principal.CanRead(personal) || !principal.CanWrite(personal) {
		t.Fatalf("unexpected principal: %+v", principal)
	}

	if _, err := server.dispatch(context.Background(), principal, "hippora_core_recall", json.RawMessage(`{"query":"project design","top_k":5}`)); err != nil { t.Fatal(err) }
	if len(api.recallInput.VisibleScopes) != 1 || api.recallInput.VisibleScopes[0] != personal {
		t.Fatalf("recall scopes=%v, want only credential grants", api.recallInput.VisibleScopes)
	}

	project := domain.Scope{Type: domain.ScopeProject, ID: "project-a"}
	_, err = server.dispatch(context.Background(), principal, "hippora_core_create_memory", json.RawMessage(`{"type":"fact","content":"blocked","scope":{"type":"project","id":"project-a"},"idempotency_key":"blocked"}`))
	if !errors.Is(err, httpapi.ErrForbidden) { t.Fatalf("unauthorized create error=%v, want ErrForbidden", err) }
	if api.created.Content != "" { t.Fatal("unauthorized create reached Core API") }

	_, err = server.dispatch(context.Background(), principal, "hippora_core_create_memory", json.RawMessage(`{"type":"fact","content":"personal note","scope":{"type":"personal"},"importance":0.5,"confidence":1,"idempotency_key":"create-1"}`))
	if err != nil { t.Fatalf("authorized create: %v", err) }
	if api.created.Scope != personal || api.created.IdempotencyKey != "create-1" { t.Fatalf("create input=%+v", api.created) }

	_, err = server.dispatch(context.Background(), principal, "hippora_core_get_memory", json.RawMessage(`{"memory_id":"created"}`))
	if err != nil { t.Fatalf("authorized get: %v", err) }
	api.memory.Scope = project
	_, err = server.dispatch(context.Background(), principal, "hippora_core_get_memory", json.RawMessage(`{"memory_id":"created"}`))
	if err == nil { t.Fatal("out-of-scope get unexpectedly succeeded") }
}

func TestCoreMCPRejectsMissingCredentialConfiguration(t *testing.T) {
	server := NewCore(&coreAPIFake{}, nil, "", nil, nil)
	if err := server.Serve(context.Background()); err == nil { t.Fatal("Serve accepted missing authorizer and token") }
}

func TestCoreMCPStrictArgumentsRejectUnknownFields(t *testing.T) {
	var input struct { Query string `json:"query"` }
	err := decodeStrict(json.RawMessage(`{"query":"ok","visible_scopes":[]}`), &input)
	if err == nil { t.Fatal("decodeStrict accepted unknown field") }
}

var _ appapi.API = (*coreAPIFake)(nil)
var _ httpapi.Authorizer = (*httpapi.FileAuthorizer)(nil)


func TestCoreMCPServeStdioLifecycleAndToolResults(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "stdio-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":""}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":"architecture","top_k":5}}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatalf("Serve: %v", err) }

	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 5 { t.Fatalf("got %d responses, want 5 (notification must not receive a response): %s", len(lines), output.String()) }
	responses := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var response map[string]any
		if err := json.Unmarshal([]byte(line), &response); err != nil { t.Fatalf("invalid JSON-RPC output %q: %v", line, err) }
		if response["jsonrpc"] != "2.0" { t.Fatalf("unexpected JSON-RPC version: %#v", response) }
		responses = append(responses, response)
	}
	if responses[0]["id"] != float64(1) || responses[1]["id"] != float64(2) || responses[2]["id"] != float64(3) {
		t.Fatalf("response IDs/order mismatch: %#v", responses)
	}
	initialize := responses[0]["result"].(map[string]any)
	if initialize["protocolVersion"] != "2024-11-05" { t.Fatalf("unexpected initialize result: %#v", initialize) }
	list := responses[2]["result"].(map[string]any)
	if len(list["tools"].([]any)) != 8 { t.Fatalf("expected eight advertised tools: %#v", list) }

	failedCall := responses[3]
	failedResult, ok := failedCall["result"].(map[string]any)
	if !ok || failedResult["isError"] != true { t.Fatalf("tool failure must be an MCP isError result, got %#v", failedCall) }
	if _, exists := failedCall["error"]; exists { t.Fatalf("tool execution failure must not be a JSON-RPC protocol error: %#v", failedCall) }

	successCall := responses[4]
	successResult, ok := successCall["result"].(map[string]any)
	if !ok || successResult["isError"] == true { t.Fatalf("expected successful MCP tool result, got %#v", successCall) }
	content := successResult["content"].([]any)
	if len(content) != 1 { t.Fatalf("unexpected tool content: %#v", content) }
}

func TestCoreMCPServeRejectsMalformedToolParamsAsJSONRPCInvalidParams(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "stdio-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }

	input := strings.Join(append(coreMCPInitializedMessages(), `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":null}`), "\n") + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatal(err) }
	var response map[string]any
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 { t.Fatalf("responses=%d, want initialize + invalid params", len(lines)) }
	if err := json.Unmarshal([]byte(lines[1]), &response); err != nil { t.Fatal(err) }
	protocolError, ok := response["error"].(map[string]any)
	if !ok || protocolError["code"] != float64(-32602) { t.Fatalf("expected JSON-RPC invalid params, got %#v", response) }
}

func TestParseToolCallParamsRequiresObjectNameAndArguments(t *testing.T) {
	cases := []struct {
		name string
		raw string
		wantErr bool
	}{
		{name:"null params",raw:`null`,wantErr:true},
		{name:"array params",raw:`[]`,wantErr:true},
		{name:"missing name",raw:`{"arguments":{}}`,wantErr:true},
		{name:"empty name",raw:`{"name":" ","arguments":{}}`,wantErr:true},
		{name:"missing arguments",raw:`{"name":"hippora_core_recall"}`,wantErr:true},
		{name:"null arguments",raw:`{"name":"hippora_core_recall","arguments":null}`,wantErr:true},
		{name:"scalar arguments",raw:`{"name":"hippora_core_recall","arguments":"bad"}`,wantErr:true},
		{name:"valid call",raw:`{"name":"hippora_core_recall","arguments":{"query":"hello"}}`},
	}
	for _,tc:=range cases {
		t.Run(tc.name,func(t *testing.T) {
			params,err:=parseToolCallParams(json.RawMessage(tc.raw))
				if tc.wantErr {
					if err==nil { t.Fatalf("parseToolCallParams(%s) unexpectedly succeeded: %+v",tc.raw,params) }
					return
				}
				if err!=nil { t.Fatalf("parseToolCallParams(%s): %v",tc.raw,err) }
				if params.Name!="hippora_core_recall" || len(params.Arguments)==0 { t.Fatalf("unexpected params: %+v",params) }
		})
	}
}

func TestCoreMCPUpdateArchiveRestoreRequireWritableScope(t *testing.T) {
	personal := domain.Scope{Type:domain.ScopePersonal}
	project := domain.Scope{Type:domain.ScopeProject,ID:"project-a"}
	api := &coreAPIFake{memory:domain.Memory{ID:"memory-1",Type:"fact",Content:"before",Scope:personal,Status:domain.MemoryActive}}
	server := NewCore(api,nil,"",nil,nil)
	readOnly := httpapi.Principal{ReadableScopes:[]domain.Scope{personal}}
	writer := httpapi.Principal{ReadableScopes:[]domain.Scope{personal},WritableScopes:[]domain.Scope{personal}}

	content := "after"
	updateArgs := json.RawMessage(`{"memory_id":"memory-1","content":"after","idempotency_key":"update-1"}`)
	if _,err:=server.dispatch(context.Background(),readOnly,"hippora_core_update_memory",updateArgs);err==nil {
		t.Fatal("read-only principal unexpectedly updated memory")
	}
	if api.updated { t.Fatal("unauthorized update reached Core API") }
	if _,err:=server.dispatch(context.Background(),writer,"hippora_core_update_memory",updateArgs);err!=nil {
		t.Fatalf("authorized update: %v",err)
	}
	if !api.updated || api.memory.Content!=content { t.Fatalf("update not applied: %+v",api.memory) }

	transitionArgs:=json.RawMessage(`{"memory_id":"memory-1","idempotency_key":"archive-1"}`)
	if _,err:=server.dispatch(context.Background(),readOnly,"hippora_core_archive_memory",transitionArgs);err==nil {
		t.Fatal("read-only principal unexpectedly archived memory")
	}
	if api.archived { t.Fatal("unauthorized archive reached Core API") }
	if _,err:=server.dispatch(context.Background(),writer,"hippora_core_archive_memory",transitionArgs);err!=nil {
		t.Fatalf("authorized archive: %v",err)
	}
	if !api.archived || api.memory.Status!=domain.MemoryArchived { t.Fatalf("archive not applied: %+v",api.memory) }

	restoreArgs:=json.RawMessage(`{"memory_id":"memory-1","idempotency_key":"restore-1"}`)
	if _,err:=server.dispatch(context.Background(),readOnly,"hippora_core_restore_memory",restoreArgs);err==nil {
		t.Fatal("read-only principal unexpectedly restored memory")
	}
	if api.restored { t.Fatal("unauthorized restore reached Core API") }
	if _,err:=server.dispatch(context.Background(),writer,"hippora_core_restore_memory",restoreArgs);err!=nil {
		t.Fatalf("authorized restore: %v",err)
	}
	if !api.restored || api.memory.Status!=domain.MemoryActive { t.Fatalf("restore not applied: %+v",api.memory) }

	api.memory.Scope=project
	if _,err:=server.dispatch(context.Background(),writer,"hippora_core_update_memory",updateArgs);err==nil {
		t.Fatal("out-of-scope update unexpectedly succeeded")
	}
}


func TestCoreMCPToolSchemasAreStrictAndMatchMutationContracts(t *testing.T) {
	server := NewCore(&coreAPIFake{}, nil, "", nil, nil)
	tools := server.tools()
	if len(tools) != 8 {
		t.Fatalf("tool count=%d, want 8", len(tools))
	}
	byName := make(map[string]tool, len(tools))
	for _, item := range tools {
		byName[item.Name] = item
	}
	cases := []struct {
		name       string
		required   []string
		properties map[string]string
	}{
		{name: "hippora_core_recall", required: []string{"query"}, properties: map[string]string{
			"query": "string", "top_k": "integer",
		}},
		{name: "hippora_core_ingest_event", required: []string{"event_id", "agent_id", "session_id", "event_type", "content", "source_record_id", "scope"}, properties: map[string]string{
			"event_id": "string", "agent_id": "string", "session_id": "string", "event_type": "string",
			"content": "string", "actor": "string", "occurred_at": "string", "source_uri": "string",
			"source_record_id": "string", "scope": "object", "metadata": "object",
		}},
		{name: "hippora_core_create_memory", required: []string{"type", "content", "scope", "idempotency_key"}, properties: map[string]string{
			"type": "string", "content": "string", "scope": "object", "importance": "number",
			"confidence": "number", "idempotency_key": "string",
		}},
		{name: "hippora_core_get_memory", required: []string{"memory_id"}, properties: map[string]string{
			"memory_id": "string",
		}},
		{name: "hippora_core_update_memory", required: []string{"memory_id", "idempotency_key"}, properties: map[string]string{
			"memory_id": "string", "content": "string", "type": "string", "importance": "number",
			"confidence": "number", "tags": "array", "entities": "array", "metadata": "object",
			"source_ref": "string", "idempotency_key": "string",
		}},
		{name: "hippora_core_archive_memory", required: []string{"memory_id", "idempotency_key"}, properties: map[string]string{
			"memory_id": "string", "idempotency_key": "string",
		}},
		{name: "hippora_core_restore_memory", required: []string{"memory_id", "idempotency_key"}, properties: map[string]string{
			"memory_id": "string", "idempotency_key": "string",
		}},
		{name: "hippora_core_delete_memory", required: []string{"memory_id", "idempotency_key"}, properties: map[string]string{
			"memory_id": "string", "idempotency_key": "string",
		}},
	}
	if len(byName) != len(cases) {
		t.Fatalf("advertised unique tool count=%d, want %d", len(byName), len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item, ok := byName[tc.name]
			if !ok {
				t.Fatalf("missing tool %q", tc.name)
			}
			schema := item.InputSchema
			if schema["type"] != "object" || schema["additionalProperties"] != false {
				t.Fatalf("schema must be a strict object: %#v", schema)
			}
			props, ok := schema["properties"].(map[string]any)
			if !ok {
				t.Fatalf("properties missing: %#v", schema)
			}
			if len(props) != len(tc.properties) {
				t.Fatalf("property count=%d, want %d: %#v", len(props), len(tc.properties), props)
			}
			for name, wantType := range tc.properties {
				property, ok := props[name].(map[string]any)
				if !ok {
					t.Errorf("property %q missing or not an object: %#v", name, props[name])
					continue
				}
				if property["type"] != wantType {
					t.Errorf("property %q type=%v, want %q", name, property["type"], wantType)
				}
			}
			required, ok := schema["required"].([]string)
			if !ok {
				t.Fatalf("required fields missing or wrong type: %#v", schema["required"])
			}
			if len(required) != len(tc.required) {
				t.Fatalf("required fields=%v, want exactly %v", required, tc.required)
			}
			requiredSet := make(map[string]bool, len(required))
			for _, name := range required {
				if requiredSet[name] {
					t.Errorf("required field %q is duplicated", name)
				}
				requiredSet[name] = true
			}
			for _, name := range tc.required {
				if !requiredSet[name] {
					t.Errorf("required field %q missing: %v", name, required)
				}
			}
		})
	}

	// The create tool's nested Scope object is strict as well; callers must
	// provide a recognized scope type and cannot smuggle arbitrary fields.
	createSchema := byName["hippora_core_create_memory"].InputSchema
	createProperties := createSchema["properties"].(map[string]any)
	scopeSchema := createProperties["scope"].(map[string]any)
	if scopeSchema["type"] != "object" || scopeSchema["additionalProperties"] != false {
		t.Fatalf("scope schema must be a strict object: %#v", scopeSchema)
	}
	scopeProperties := scopeSchema["properties"].(map[string]any)
	scopeType := scopeProperties["type"].(map[string]any)
	enum, ok := scopeType["enum"].([]string)
	if !ok || len(enum) != 3 {
		t.Fatalf("scope type enum=%#v, want personal/project/agent_private", scopeType["enum"])
	}
	scopeRequired, ok := scopeSchema["required"].([]string)
	if !ok || len(scopeRequired) != 1 || scopeRequired[0] != "type" {
		t.Fatalf("scope required=%#v, want [type]", scopeSchema["required"])
	}
}

func TestCoreMCPServeMutationToolsAndStrictArgumentErrors(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type:domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "mutation-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry); if err != nil { t.Fatal(err) }
	api := &coreAPIFake{memory:domain.Memory{ID:"memory-serve",Type:"fact",Content:"before",Scope:personal,Status:domain.MemoryActive}}
	input := strings.Join(append(coreMCPInitializedMessages(), []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"hippora_core_update_memory","arguments":{"memory_id":"memory-serve","content":"after","idempotency_key":"update-serve"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"hippora_core_archive_memory","arguments":{"memory_id":"memory-serve","idempotency_key":"archive-serve"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"hippora_core_restore_memory","arguments":{"memory_id":"memory-serve","idempotency_key":"restore-serve"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"hippora_core_update_memory","arguments":{"memory_id":"memory-serve","unexpected":true,"idempotency_key":"bad"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"hippora_core_archive_memory","arguments":{"memory_id":"memory-serve"}}}`,
	}...), "\n")+"\n"
	var output bytes.Buffer
	server:=NewCore(api,authorizer,token,strings.NewReader(input),&output)
	if err:=server.Serve(context.Background());err!=nil { t.Fatalf("Serve: %v",err) }
	lines:=strings.Split(strings.TrimSpace(output.String()),"\n")
	if len(lines)>0 { lines = lines[1:] } // discard initialize response; notification has no response
	if len(lines)!=5 { t.Fatalf("responses=%d, want 5: %s",len(lines),output.String()) }
	for i,line:=range lines {
		var response map[string]any
		if err:=json.Unmarshal([]byte(line),&response);err!=nil { t.Fatalf("response %d invalid JSON: %v",i+1,err) }
		if response["id"]!=float64(i+1) { t.Errorf("response %d id=%v",i+1,response["id"]) }
		if i<3 {
			result,ok:=response["result"].(map[string]any)
			if !ok || result["isError"]==true { t.Errorf("mutation call %d failed: %#v",i+1,response) }
		} else {
			result,ok:=response["result"].(map[string]any)
			if !ok || result["isError"]!=true { t.Errorf("invalid arguments call %d must return MCP isError: %#v",i+1,response) }
			if _,ok:=response["error"];ok { t.Errorf("tool argument failure must not become JSON-RPC error: %#v",response) }
		}
	}
	if !api.updated || !api.archived || !api.restored { t.Fatalf("mutation dispatch incomplete: updated=%v archived=%v restored=%v",api.updated,api.archived,api.restored) }
}


func TestCoreMCPServeReturnsJSONRPCParseAndInvalidRequestErrors(t *testing.T) {
	registryDir:=filepath.Join(t.TempDir(),"private")
	if err:=os.Mkdir(registryDir,0700);err!=nil { t.Fatal(err) }
	registry:=filepath.Join(registryDir,"agents.json")
	personal:=domain.Scope{Type:domain.ScopePersonal}
	token,err:=httpapi.ProvisionCredential(registry,"protocol-agent",[]domain.Scope{personal},[]domain.Scope{personal})
	if err!=nil { t.Fatal(err) }
	authorizer,err:=httpapi.LoadFileAuthorizer(registry);if err!=nil { t.Fatal(err) }
	input:=strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":`,
		`{"jsonrpc":"1.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3}`,
		`[]`,
		`"scalar"`,
		`42`,
		`{"jsonrpc":2,"id":4,"method":"ping"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	server:=NewCore(&coreAPIFake{},authorizer,token,strings.NewReader(input),&output)
	if err:=server.Serve(context.Background());err!=nil { t.Fatalf("Serve: %v",err) }
	lines:=strings.Split(strings.TrimSpace(output.String()),"\n")
	if len(lines)!=7 { t.Fatalf("responses=%d, want parse + six invalid request responses: %s",len(lines),output.String()) }
	wantCodes:=[]float64{-32700,-32600,-32600,-32600,-32600,-32600,-32600}
	for i,line:=range lines {
		var response map[string]any
		if err:=json.Unmarshal([]byte(line),&response);err!=nil { t.Fatalf("invalid response JSON: %v",err) }
		protocolError,ok:=response["error"].(map[string]any)
		if !ok || protocolError["code"]!=wantCodes[i] { t.Errorf("response %d error=%#v, want code %v",i+1,response["error"],wantCodes[i]) }
		if i==6 && response["id"]!=float64(4) { t.Errorf("invalid typed request must preserve valid id 4, got %v",response["id"]) }
	}
}

func TestCoreMCPServeAuthenticationFailureIsSanitized(t *testing.T) {
	registryDir:=filepath.Join(t.TempDir(),"private")
	if err:=os.Mkdir(registryDir,0700);err!=nil { t.Fatal(err) }
	registry:=filepath.Join(registryDir,"agents.json")
	personal:=domain.Scope{Type:domain.ScopePersonal}
	_,err:=httpapi.ProvisionCredential(registry,"valid-agent",[]domain.Scope{personal},[]domain.Scope{personal})
	if err!=nil { t.Fatal(err) }
	authorizer,err:=httpapi.LoadFileAuthorizer(registry);if err!=nil { t.Fatal(err) }
	input:=strings.Join(append(coreMCPInitializedMessages(), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":"secret"}}}`),"\n")+"\n"
	var output bytes.Buffer
	server:=NewCore(&coreAPIFake{},authorizer,"invalid-token",strings.NewReader(input),&output)
	if err:=server.Serve(context.Background());err!=nil { t.Fatal(err) }
	var response map[string]any
	lines:=strings.Split(strings.TrimSpace(output.String()),"\n")
	if len(lines)!=2 { t.Fatalf("responses=%d, want initialize + tool error",len(lines)) }
	if err:=json.Unmarshal([]byte(lines[1]),&response);err!=nil { t.Fatal(err) }
	result,ok:=response["result"].(map[string]any)
	if !ok || result["isError"]!=true { t.Fatalf("expected MCP tool error, got %#v",response) }
	content:=result["content"].([]any)
	text:=content[0].(map[string]any)["text"].(string)
	if strings.Contains(text,"invalid-token") || !strings.Contains(text,"authentication failed") { t.Fatalf("authentication error not sanitized: %q",text) }
}


func TestCoreMCPAdvertisesOnlyToolsAndRejectsUnsupportedCapabilities(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "capability-test-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"hippora://memory/example"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"prompts/list"}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatal(err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 4 { t.Fatalf("responses=%d, want 4: %s", len(lines), output.String()) }
	var initialize map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &initialize); err != nil { t.Fatal(err) }
	result := initialize["result"].(map[string]any)
	capabilities := result["capabilities"].(map[string]any)
	if len(capabilities) != 1 { t.Fatalf("advertised capabilities=%#v, want tools only", capabilities) }
	if _, ok := capabilities["tools"]; !ok { t.Fatalf("tools capability missing: %#v", capabilities) }
	for i, line := range lines[1:] {
		var response map[string]any
		if err := json.Unmarshal([]byte(line), &response); err != nil { t.Fatal(err) }
		protocolError, ok := response["error"].(map[string]any)
		if !ok || protocolError["code"] != float64(-32601) {
			t.Errorf("unsupported method response %d = %#v, want method-not-found (-32601)", i+2, response)
		}
	}
}

func TestCoreMCPLifecycleNegotiatesVersionAndEnforcesInitialization(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "lifecycle-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatalf("Serve: %v", err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 5 { t.Fatalf("responses=%d, want 5 (initialized notification has no response): %s", len(lines), output.String()) }
	responses := make([]map[string]any, len(lines))
	for i, line := range lines {
		if err := json.Unmarshal([]byte(line), &responses[i]); err != nil { t.Fatalf("response %d: %v", i, err) }
	}
	if _, ok := responses[0]["result"].(map[string]any); !ok { t.Fatalf("ping before initialize must succeed: %#v", responses[0]) }
	preInitError, ok := responses[2]["error"].(map[string]any)
	if !ok || preInitError["code"] != float64(-32600) { t.Fatalf("tools/list before initialized notification must fail: %#v", responses[2]) }
	initialize := responses[1]["result"].(map[string]any)
	if initialize["protocolVersion"] != "2024-11-05" { t.Fatalf("server must select its supported version, got %#v", initialize) }
	if _, ok := responses[3]["result"].(map[string]any); !ok { t.Fatalf("tools/list after initialized notification must succeed: %#v", responses[3]) }
	duplicateError, ok := responses[4]["error"].(map[string]any)
	if !ok || duplicateError["code"] != float64(-32600) { t.Fatalf("duplicate initialize must be rejected: %#v", responses[4]) }
}


func TestCoreMCPRejectsMalformedInitializeParams(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "invalid-init-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{}}}` + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatal(err) }
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil { t.Fatal(err) }
	protocolError, ok := response["error"].(map[string]any)
	if !ok || protocolError["code"] != float64(-32602) { t.Fatalf("expected invalid initialize params, got %#v", response) }
}


func TestCoreMCPRequiresInitializeAsFirstNonPingRequest(t *testing.T) {
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil { t.Fatal(err) }
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "early-request-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatal(err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 { t.Fatalf("responses=%d, want 2", len(lines)) }
	for _, line := range lines {
		var response map[string]any
		if err := json.Unmarshal([]byte(line), &response); err != nil { t.Fatal(err) }
		protocolError, ok := response["error"].(map[string]any)
		if !ok || protocolError["code"] != float64(-32600) { t.Errorf("initialize must be the first non-ping request: %#v", response) }
	}
}


type coreMCPFailingWriter struct { err error }
func (w coreMCPFailingWriter) Write([]byte) (int, error) { return 0, w.err }

type coreMCPShortWriter struct{}
func (coreMCPShortWriter) Write(p []byte) (int, error) {
	if len(p) == 0 { return 0, nil }
	return len(p)-1, nil
}

func coreMCPTransportCredentials(t *testing.T) (string, httpapi.Authorizer) {
	t.Helper()
	registryDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(registryDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(registryDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(registryDir, "agents.json")
	personal := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "transport-agent", []domain.Scope{personal}, []domain.Scope{personal})
	if err != nil { t.Fatal(err) }
	authorizer, err := httpapi.LoadFileAuthorizer(registry)
	if err != nil { t.Fatal(err) }
	return token, authorizer
}

func TestCoreMCPStdioRejectsOversizedAndTruncatedMessages(t *testing.T) {
	token, authorizer := coreMCPTransportCredentials(t)
	t.Run("oversized", func(t *testing.T) {
		input := strings.NewReader(strings.Repeat("x", maxCoreMCPMessageBytes+1) + "\n")
		server := NewCore(&coreAPIFake{}, authorizer, token, input, &bytes.Buffer{})
		err := server.Serve(context.Background())
		if !errors.Is(err, errCoreMCPMessageTooLarge) { t.Fatalf("Serve error=%v, want oversized message error", err) }
	})
	t.Run("truncated", func(t *testing.T) {
		input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
		server := NewCore(&coreAPIFake{}, authorizer, token, input, &bytes.Buffer{})
		err := server.Serve(context.Background())
		if !errors.Is(err, io.ErrUnexpectedEOF) { t.Fatalf("Serve error=%v, want unexpected EOF", err) }
	})
}

func TestCoreMCPStdioPropagatesOutputWriteFailures(t *testing.T) {
	token, authorizer := coreMCPTransportCredentials(t)
	input := `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n"
	t.Run("writer error", func(t *testing.T) {
		writeErr := errors.New("broken stdout")
		server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), coreMCPFailingWriter{err:writeErr})
		err := server.Serve(context.Background())
		if !errors.Is(err, writeErr) { t.Fatalf("Serve error=%v, want writer error", err) }
	})
	t.Run("short write", func(t *testing.T) {
		server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), coreMCPShortWriter{})
		err := server.Serve(context.Background())
		if !errors.Is(err, io.ErrShortWrite) { t.Fatalf("Serve error=%v, want io.ErrShortWrite", err) }
	})
}

func TestCoreMCPStdioHonorsCanceledContextBeforeReading(t *testing.T) {
	token, authorizer := coreMCPTransportCredentials(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &output)
	err := server.Serve(ctx)
	if !errors.Is(err, context.Canceled) { t.Fatalf("Serve error=%v, want context.Canceled", err) }
	if output.Len() != 0 { t.Fatalf("canceled server wrote output: %s", output.String()) }
}

func TestCoreMCPStdioRejectsInvalidUTF8AsParseError(t *testing.T) {
	token, authorizer := coreMCPTransportCredentials(t)
	input := append([]byte{0xff, '\n'}, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")...)
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, bytes.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil { t.Fatalf("Serve: %v", err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 { t.Fatalf("responses=%d, want parse error + ping: %s", len(lines), output.String()) }
	var parseResponse map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &parseResponse); err != nil { t.Fatal(err) }
	protocolError, ok := parseResponse["error"].(map[string]any)
	if !ok || protocolError["code"] != float64(-32700) { t.Fatalf("invalid UTF-8 response=%#v", parseResponse) }
}


func TestCoreMCPValidatesJSONRPCEnvelopeAndNotificationBoundary(t *testing.T) {
	token, authorizer := coreMCPTransportCredentials(t)
	input := strings.Join([]string{
		`{"jsonrpc":"1.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/unknown"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":[],"method":"ping"}`,
		`{"jsonrpc":"2.0","id":{},"method":"ping"}`,
		`{"jsonrpc":"2.0"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	server := NewCore(&coreAPIFake{}, authorizer, token, strings.NewReader(input), &output)
	if err := server.Serve(context.Background()); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("responses=%d, want 6 (invalid version, initialize, two invalid IDs, missing method, tools/list): %s", len(lines), output.String())
	}
	wantIDs := []any{nil, float64(1), nil, nil, nil, float64(2)}
	for i, line := range lines {
		var response map[string]any
		if err := json.Unmarshal([]byte(line), &response); err != nil {
			t.Fatalf("response %d invalid JSON: %v", i+1, err)
		}
		if response["id"] != wantIDs[i] {
			t.Errorf("response %d id=%v, want %v", i+1, response["id"], wantIDs[i])
		}
		if i == 0 || (i >= 2 && i <= 4) {
			protocolError, ok := response["error"].(map[string]any)
			if !ok || protocolError["code"] != float64(-32600) {
				t.Errorf("response %d error=%#v, want invalid request", i+1, response["error"])
			}
		}
	}
	var toolsResponse map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &toolsResponse); err != nil {
		t.Fatal(err)
	}
	if _, ok := toolsResponse["result"].(map[string]any); !ok {
		t.Fatalf("valid initialized notification must unlock tools/list: %#v", toolsResponse)
	}
}

func TestCoreMCPValidatesJSONRPCRequestIDTypes(t *testing.T) {
	cases := []struct {
		name string
		id string
		valid bool
	}{
		{name: "string", id: `"request-1"`, valid: true},
		{name: "number", id: "42", valid: true},
		{name: "null", id: "null", valid: true},
		{name: "array", id: "[]", valid: false},
		{name: "object", id: "{}", valid: false},
		{name: "boolean", id: "true", valid: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validRPCRequestID(json.RawMessage(tc.id)); got != tc.valid {
				t.Fatalf("validRPCRequestID(%s)=%v, want %v", tc.id, got, tc.valid)
			}
		})
	}
}


func TestCoreMCPDeleteRequiresWritableGrantedScope(t *testing.T) {
	personal := domain.Scope{Type: domain.ScopePersonal}
	project := domain.Scope{Type: domain.ScopeProject, ID: "project-a"}
	api := &coreAPIFake{memory: domain.Memory{
		ID: "memory-delete", Type: "fact", Content: "private",
		Scope: personal, Status: domain.MemoryActive,
	}}
	server := NewCore(api, nil, "", nil, nil)
	args := json.RawMessage(`{"memory_id":"memory-delete","idempotency_key":"delete-1"}`)

	readOnly := httpapi.Principal{ReadableScopes: []domain.Scope{personal}}
	if _, err := server.dispatch(context.Background(), readOnly, "hippora_core_delete_memory", args); err == nil {
		t.Fatal("read-only principal unexpectedly deleted memory")
	}
	if api.deleted {
		t.Fatal("unauthorized delete reached Core API")
	}

	outOfScopeWriter := httpapi.Principal{
		ReadableScopes: []domain.Scope{project},
		WritableScopes: []domain.Scope{project},
	}
	if _, err := server.dispatch(context.Background(), outOfScopeWriter, "hippora_core_delete_memory", args); err == nil {
		t.Fatal("writer for another scope unexpectedly deleted memory")
	}
	if api.deleted {
		t.Fatal("out-of-scope delete reached Core API")
	}

	writer := httpapi.Principal{
		ReadableScopes: []domain.Scope{personal},
		WritableScopes: []domain.Scope{personal},
	}
	if _, err := server.dispatch(context.Background(), writer, "hippora_core_delete_memory", args); err != nil {
		t.Fatalf("authorized delete: %v", err)
	}
	if !api.deleted {
		t.Fatal("authorized delete did not reach Core API")
	}
}

func TestCoreMCPDeleteRequiresIdempotencyKey(t *testing.T) {
	personal := domain.Scope{Type: domain.ScopePersonal}
	api := &coreAPIFake{memory: domain.Memory{
		ID: "memory-delete", Type: "fact", Content: "private",
		Scope: personal, Status: domain.MemoryActive,
	}}
	server := NewCore(api, nil, "", nil, nil)
	writer := httpapi.Principal{
		ReadableScopes: []domain.Scope{personal},
		WritableScopes: []domain.Scope{personal},
	}
	_, err := server.dispatch(context.Background(), writer, "hippora_core_delete_memory",
		json.RawMessage(`{"memory_id":"memory-delete"}`))
	if err == nil || !strings.Contains(err.Error(), "idempotency_key") {
		t.Fatalf("delete error=%v, want required idempotency key", err)
	}
	if api.deleted {
		t.Fatal("delete without idempotency key reached Core API")
	}
}


type blockingCoreMCPInput struct {
	readStarted chan struct{}
	closed      chan struct{}
	once        sync.Once
}

func newBlockingCoreMCPInput() *blockingCoreMCPInput {
	return &blockingCoreMCPInput{readStarted: make(chan struct{}), closed: make(chan struct{})}
}

func (r *blockingCoreMCPInput) Read([]byte) (int, error) {
	select {
	case <-r.readStarted:
	default:
		close(r.readStarted)
	}
	<-r.closed
	return 0, os.ErrClosed
}

func (r *blockingCoreMCPInput) Close() error {
	r.once.Do(func() { close(r.closed) })
	return nil
}

func TestCoreMCPServeCancellationInterruptsBlockedStdinWait(t *testing.T) {
	token, authorizer := coreMCPTransportCredentials(t)
	input := newBlockingCoreMCPInput()
	server := NewCore(&coreAPIFake{}, authorizer, token, input, &bytes.Buffer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()

	<-input.readStarted
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve error=%v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after cancellation while stdin was blocked")
	}

	select {
	case <-input.closed:
	default:
		t.Fatal("Serve did not close the closable stdin after cancellation")
	}
}
