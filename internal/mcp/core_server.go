package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	appapi "hippora/internal/application"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

const maxCoreMCPMessageBytes = 1 << 20

var errCoreMCPMessageTooLarge = errors.New("Core MCP stdio message exceeds 1 MiB")

// CoreServer exposes the canonical Core API over MCP stdio. Identity and
// grants are resolved from the same protected credential registry as HTTP;
// tool arguments can select a scope only when the principal has that grant.
type CoreServer struct {
	api appapi.API
	authorizer httpapi.Authorizer
	token string
	in *bufio.Reader
	input io.Reader
	out io.Writer

	initializeReceived bool
	initialized bool
	preInitializationRequestSeen bool
	writeErr error
}

func NewCore(api appapi.API, authorizer httpapi.Authorizer, token string, in io.Reader, out io.Writer) *CoreServer {
	return &CoreServer{api:api,authorizer:authorizer,token:token,in:bufio.NewReader(in),input:in,out:out}
}

func (s *CoreServer) Serve(ctx context.Context) error {
	if s==nil || s.api==nil || s.authorizer==nil || strings.TrimSpace(s.token)=="" || s.in==nil || s.out==nil {
		return errors.New("Core MCP requires an API, authorizer, Agent token, stdin, and stdout")
	}
	for {
		if s.writeErr != nil {
			return fmt.Errorf("write Core MCP stdio response: %w", s.writeErr)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := s.readMessageContext(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) { return nil }
			return fmt.Errorf("read Core MCP stdio message: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var req rpcRequest
		if !utf8.Valid(line) {
			s.write(rpcResponse{JSONRPC:"2.0",ID:json.RawMessage("null"),Error:&rpcError{Code:-32700,Message:"parse error"}})
			continue
		}
		// Separate JSON syntax errors from valid JSON values that violate the
		// JSON-RPC request-object contract.
		var value any
		if err := json.Unmarshal(line, &value); err != nil {
			s.write(rpcResponse{JSONRPC:"2.0",ID:json.RawMessage("null"),Error:&rpcError{Code:-32700,Message:"parse error"}})
			continue
		}
		if _, ok := value.(map[string]any); !ok {
			s.write(rpcResponse{JSONRPC:"2.0",ID:json.RawMessage("null"),Error:&rpcError{Code:-32600,Message:"invalid request"}})
			continue
		}
		var rawFields map[string]json.RawMessage
		if err := json.Unmarshal(line, &rawFields); err != nil {
			s.write(rpcResponse{JSONRPC:"2.0",ID:json.RawMessage("null"),Error:&rpcError{Code:-32600,Message:"invalid request"}})
			continue
		}
		responseID := json.RawMessage("null")
		if candidate := rawFields["id"]; validRPCRequestID(candidate) {
			responseID = candidate
		}
		if err := json.Unmarshal(line, &req); err != nil {
			s.write(rpcResponse{JSONRPC:"2.0",ID:responseID,Error:&rpcError{Code:-32600,Message:"invalid request"}})
			continue
		}
		if validRPCRequestID(req.ID) {
			responseID = req.ID
		}
		if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
			s.write(rpcResponse{JSONRPC:"2.0",ID:responseID,Error:&rpcError{Code:-32600,Message:"invalid request"}})
			continue
		}
		if len(req.ID) == 0 {
			if req.Method == "notifications/initialized" && s.initializeReceived {
				s.initialized = true
			}
			continue
		}
		if !validRPCRequestID(req.ID) {
			s.write(rpcResponse{JSONRPC:"2.0",ID:json.RawMessage("null"),Error:&rpcError{Code:-32600,Message:"invalid request"}})
			continue
		}
		if req.Method != "ping" && req.Method != "initialize" && !s.initializeReceived {
			s.preInitializationRequestSeen = true
		}
		s.handle(ctx,req)
	}
}

// validRPCRequestID accepts the JSON-RPC 2.0 request ID types: string, number, or null.
func validRPCRequestID(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return false
	}
	switch value.(type) {
	case nil, string, float64:
		return true
	default:
		return false
	}
}


type coreMCPReadResult struct {
	line []byte
	err  error
}

// readMessageContext keeps the server loop responsive to cancellation even
// when the underlying stdin Read cannot itself be interrupted. If the input
// is closable, it is closed as a best-effort way to stop the reader goroutine.
func (s *CoreServer) readMessageContext(ctx context.Context) ([]byte, error) {
	result := make(chan coreMCPReadResult, 1)
	go func() {
		line, err := s.readMessage()
		result <- coreMCPReadResult{line: line, err: err}
	}()

	select {
	case <-ctx.Done():
		if closer, ok := s.input.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, ctx.Err()
	case read := <-result:
		return read.line, read.err
	}
}

func (s *CoreServer) readMessage() ([]byte, error) {
	var line []byte
	for {
		fragment, err := s.in.ReadSlice('\n')
		if len(line)+len(fragment) > maxCoreMCPMessageBytes {
			return nil, errCoreMCPMessageTooLarge
		}
		line = append(line, fragment...)
		if err == nil {
			return line, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(line) == 0 {
				return nil, io.EOF
			}
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
}

func (s *CoreServer) principal(ctx context.Context)(httpapi.Principal,error) {
	req,_:=http.NewRequestWithContext(ctx,http.MethodPost,"http://localhost/mcp",nil)
	req.Header.Set("Authorization","Bearer "+s.token)
	return httpapi.ResolvePrincipal(ctx,req,s.authorizer)
}

func (s *CoreServer) handle(ctx context.Context,req rpcRequest) {
	switch req.Method {
	case "initialize":
		if s.initializeReceived || s.preInitializationRequestSeen {
			s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Error:&rpcError{Code:-32600,Message:"initialize must be the first request"}})
			return
		}
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities map[string]json.RawMessage `json:"capabilities"`
			ClientInfo struct {
				Name string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.ProtocolVersion) == "" || params.Capabilities == nil || strings.TrimSpace(params.ClientInfo.Name) == "" || strings.TrimSpace(params.ClientInfo.Version) == "" {
			s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Error:&rpcError{Code:-32602,Message:"invalid initialize params"}})
			return
		}
		s.initializeReceived = true
		s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Result:map[string]any{
			"protocolVersion":"2024-11-05",
			"capabilities":map[string]any{"tools":map[string]any{}},
			"serverInfo":map[string]any{"name":"hippora-core","version":"0.2.0"},
		}})
	case "notifications/initialized":
		s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Error:&rpcError{Code:-32600,Message:"initialized must be sent as a notification"}})
	case "ping":
		s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Result:map[string]any{}})
	case "tools/list", "tools/call":
		if !s.initialized {
			s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Error:&rpcError{Code:-32600,Message:"server not initialized"}})
			return
		}
		if req.Method == "tools/list" {
			s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Result:map[string]any{"tools":s.tools()}})
			return
		}
		s.call(ctx,req)
	default:
		s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Error:&rpcError{Code:-32601,Message:"method not found"}})
	}
}

func (s *CoreServer) write(resp rpcResponse) {
	if s.writeErr != nil {
		return
	}
	data, err := json.Marshal(resp)
	if err != nil {
		s.writeErr = fmt.Errorf("marshal Core MCP response: %w", err)
		return
	}
	data = append(data, '\n')
	n, err := s.out.Write(data)
	if err != nil {
		s.writeErr = err
		return
	}
	if n != len(data) {
		s.writeErr = io.ErrShortWrite
	}
}

func (s *CoreServer) tools() []tool {
	return []tool{
		{Name:"hippora_core_recall",Description:"Recall memories from scopes granted to this Agent credential.",InputSchema:objectInputSchema(map[string]any{
			"query":map[string]any{"type":"string"},
			"top_k":map[string]any{"type":"integer","minimum":1,"maximum":100},
		},"query")},
		{Name:"hippora_core_ingest_event",Description:"Ingest a normalized event through Domain Policy + LLM extraction into Core Memory.",InputSchema:objectInputSchema(map[string]any{
			"event_id":map[string]any{"type":"string"},
			"agent_id":map[string]any{"type":"string"},
			"session_id":map[string]any{"type":"string"},
			"event_type":map[string]any{"type":"string"},
			"content":map[string]any{"type":"string"},
			"actor":map[string]any{"type":"string"},
			"occurred_at":map[string]any{"type":"string"},
			"source_uri":map[string]any{"type":"string"},
			"source_record_id":map[string]any{"type":"string"},
			"scope":objectInputSchema(map[string]any{
				"type":map[string]any{"type":"string","enum":[]string{"personal","project","agent_private"}},
				"id":map[string]any{"type":"string"},
			},"type"),
			"metadata":map[string]any{"type":"object","additionalProperties":map[string]any{"type":"string"}},
		},"event_id","agent_id","session_id","event_type","content","source_record_id","scope")},
		{Name:"hippora_core_create_memory",Description:"Create a memory in an explicitly granted scope.",InputSchema:objectInputSchema(map[string]any{
			"type":map[string]any{"type":"string"},
			"content":map[string]any{"type":"string"},
			"scope":objectInputSchema(map[string]any{
				"type":map[string]any{"type":"string","enum":[]string{"personal","project","agent_private"}},
				"id":map[string]any{"type":"string"},
			},"type"),
			"importance":map[string]any{"type":"number","minimum":0,"maximum":1},
			"confidence":map[string]any{"type":"number","minimum":0,"maximum":1},
			"idempotency_key":map[string]any{"type":"string"},
		},"type","content","scope","idempotency_key")},
		{Name:"hippora_core_get_memory",Description:"Get a memory only when its scope is granted to this Agent credential.",InputSchema:objectInputSchema(map[string]any{"memory_id":map[string]any{"type":"string"}},"memory_id")},
		{Name:"hippora_core_update_memory",Description:"Update fields of a memory only when its scope is writable by this Agent credential.",InputSchema:objectInputSchema(map[string]any{
			"memory_id":map[string]any{"type":"string"},
			"content":map[string]any{"type":"string"},"type":map[string]any{"type":"string"},
			"importance":map[string]any{"type":"number","minimum":0,"maximum":1},
			"confidence":map[string]any{"type":"number","minimum":0,"maximum":1},
			"tags":map[string]any{"type":"array","items":map[string]any{"type":"string"}},
			"entities":map[string]any{"type":"array","items":map[string]any{"type":"string"}},
			"metadata":map[string]any{"type":"object","additionalProperties":map[string]any{"type":"string"}},
			"source_ref":map[string]any{"type":"string"},"idempotency_key":map[string]any{"type":"string"},
		},"memory_id","idempotency_key")},
		{Name:"hippora_core_archive_memory",Description:"Archive a memory only when its scope is writable by this Agent credential.",InputSchema:objectInputSchema(map[string]any{"memory_id":map[string]any{"type":"string"},"idempotency_key":map[string]any{"type":"string"}},"memory_id","idempotency_key")},
		{Name:"hippora_core_restore_memory",Description:"Restore an archived memory only when its scope is writable by this Agent credential.",InputSchema:objectInputSchema(map[string]any{"memory_id":map[string]any{"type":"string"},"idempotency_key":map[string]any{"type":"string"}},"memory_id","idempotency_key")},
		{Name:"hippora_core_delete_memory",Description:"Logically delete a memory only when its scope is writable by this Agent credential.",InputSchema:objectInputSchema(map[string]any{"memory_id":map[string]any{"type":"string"},"idempotency_key":map[string]any{"type":"string"}},"memory_id","idempotency_key")},
	}
}

func (s *CoreServer) call(ctx context.Context,req rpcRequest) {
	params,err:=parseToolCallParams(req.Params)
	if err!=nil {
		s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Error:&rpcError{Code:-32602,Message:"invalid params"}});return
	}
	principal,err:=s.principal(ctx)
	if err!=nil {
		s.writeToolError(req.ID,errors.New("authentication failed"))
		return
	}
	result,err:=s.dispatch(ctx,principal,params.Name,params.Arguments)
	if err!=nil {
		s.writeToolError(req.ID,err)
		return
	}
	payload,_:=json.Marshal(result)
	s.write(rpcResponse{JSONRPC:"2.0",ID:req.ID,Result:map[string]any{"content":[]map[string]any{{"type":"text","text":string(payload)}}}})
}

func parseToolCallParams(raw json.RawMessage) (toolCallParams,error) {
	var params toolCallParams
	var fields map[string]json.RawMessage
	if len(raw)==0 || json.Unmarshal(raw,&fields)!=nil || fields==nil {
		return params,errors.New("tools/call params must be an object")
	}
	nameRaw,ok:=fields["name"]
	if !ok || json.Unmarshal(nameRaw,&params.Name)!=nil || strings.TrimSpace(params.Name)=="" {
		return params,errors.New("tools/call name is required")
	}
	arguments,ok:=fields["arguments"]
	if !ok {
		return params,errors.New("tools/call arguments are required")
	}
	var argumentObject map[string]json.RawMessage
	if json.Unmarshal(arguments,&argumentObject)!=nil || argumentObject==nil {
		return params,errors.New("tools/call arguments must be an object")
	}
	params.Arguments=arguments
	return params,nil
}

func (s *CoreServer) writeToolError(id json.RawMessage, err error) {
	message:=err.Error()
	payload,_:=json.Marshal(map[string]string{"error":message})
	s.write(rpcResponse{JSONRPC:"2.0",ID:id,Result:map[string]any{
		"content":[]map[string]any{{"type":"text","text":string(payload)}},
		"isError":true,
	}})
}

func (s *CoreServer) dispatch(ctx context.Context,p httpapi.Principal,name string,args json.RawMessage)(any,error) {
	switch name {
	case "hippora_core_recall":
		var input struct{ Query string `json:"query"`; TopK int `json:"top_k"` }
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if strings.TrimSpace(input.Query)=="" {return nil,errors.New("query is required")}
		result,err:=s.api.Recall(ctx,coreapp.RetrievalInput{Query:input.Query,TopK:input.TopK,VisibleScopes:append([]domain.Scope(nil),p.ReadableScopes...)})
		return result,err
	case "hippora_core_ingest_event":
		var input struct {
			EventID string `json:"event_id"`; AgentID string `json:"agent_id"`
			SessionID string `json:"session_id"`; EventType string `json:"event_type"`
			Content string `json:"content"`; Actor string `json:"actor"`
			OccurredAt string `json:"occurred_at"`; SourceURI string `json:"source_uri"`
			SourceRecordID string `json:"source_record_id"`; Scope domain.Scope `json:"scope"`; Metadata map[string]string `json:"metadata"`
		}
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if err:=input.Scope.Validate();err!=nil{return nil,err}
		if !p.CanWrite(input.Scope) {return nil,httpapi.ErrForbidden}
		var occurred time.Time
		if strings.TrimSpace(input.OccurredAt)!="" {
			parsed,err:=time.Parse(time.RFC3339Nano,input.OccurredAt); if err!=nil{return nil,err}; occurred=parsed
		}
		return s.api.IngestEvent(ctx,appapi.IngestEventInput{
			EventID:input.EventID,AgentID:input.AgentID,SessionID:input.SessionID,
			EventType:input.EventType,Content:input.Content,Actor:input.Actor,OccurredAt:occurred,
			SourceURI:input.SourceURI,SourceRecordID:input.SourceRecordID,Metadata:input.Metadata,
		})
	case "hippora_core_create_memory":
		var input struct{
			Type string `json:"type"`; Content string `json:"content"`
			Scope domain.Scope `json:"scope"`; Importance float64 `json:"importance"`
			Confidence float64 `json:"confidence"`; IdempotencyKey string `json:"idempotency_key"`
		}
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if err:=input.Scope.Validate();err!=nil{return nil,err}
		if !p.CanWrite(input.Scope) {return nil,httpapi.ErrForbidden}
		if strings.TrimSpace(input.IdempotencyKey)=="" {return nil,errors.New("idempotency_key is required")}
		return s.api.CreateMemory(ctx,coreapp.CreateMemoryInput{Type:input.Type,Content:input.Content,Scope:input.Scope,Importance:input.Importance,Confidence:input.Confidence,IdempotencyKey:input.IdempotencyKey})
	case "hippora_core_get_memory":
		var input struct{ MemoryID string `json:"memory_id"` }
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if input.MemoryID=="" {return nil,errors.New("memory_id is required")}
		memory,err:=s.api.GetMemory(ctx,domain.MemoryID(input.MemoryID));if err!=nil{return nil,err}
		if !p.CanRead(memory.Scope) {return nil,errors.New("memory not found")}
		return memory,nil
	case "hippora_core_update_memory":
		var input struct {
			MemoryID string `json:"memory_id"`
			Content *string `json:"content"`
			Type *string `json:"type"`
			Importance *float64 `json:"importance"`
			Confidence *float64 `json:"confidence"`
			Tags *[]string `json:"tags"`
			Entities *[]string `json:"entities"`
			Metadata *map[string]string `json:"metadata"`
			SourceRef *string `json:"source_ref"`
			IdempotencyKey string `json:"idempotency_key"`
		}
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if strings.TrimSpace(input.MemoryID)=="" || strings.TrimSpace(input.IdempotencyKey)=="" {return nil,errors.New("memory_id and idempotency_key are required")}
		memory,err:=s.api.GetMemory(ctx,domain.MemoryID(input.MemoryID));if err!=nil{return nil,err}
		if !p.CanRead(memory.Scope) || !p.CanWrite(memory.Scope) {return nil,errors.New("memory not found")}
		return s.api.UpdateMemory(ctx,domain.MemoryID(input.MemoryID),coreapp.UpdateMemoryInput{
			Content:input.Content,Type:input.Type,Importance:input.Importance,Confidence:input.Confidence,
			Tags:input.Tags,Entities:input.Entities,Metadata:input.Metadata,SourceRef:input.SourceRef,
			IdempotencyKey:input.IdempotencyKey,
		})
	case "hippora_core_archive_memory", "hippora_core_restore_memory":
		var input struct{ MemoryID string `json:"memory_id"`; IdempotencyKey string `json:"idempotency_key"` }
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if strings.TrimSpace(input.MemoryID)=="" || strings.TrimSpace(input.IdempotencyKey)=="" {return nil,errors.New("memory_id and idempotency_key are required")}
		memory,err:=s.api.GetMemory(ctx,domain.MemoryID(input.MemoryID));if err!=nil{return nil,err}
		if !p.CanRead(memory.Scope) || !p.CanWrite(memory.Scope) {return nil,errors.New("memory not found")}
		if name=="hippora_core_archive_memory" {
			return s.api.ArchiveMemory(ctx,domain.MemoryID(input.MemoryID),input.IdempotencyKey)
		}
		return s.api.RestoreMemory(ctx,domain.MemoryID(input.MemoryID),input.IdempotencyKey)
	case "hippora_core_delete_memory":
		var input struct{ MemoryID string `json:"memory_id"`; IdempotencyKey string `json:"idempotency_key"` }
		if err:=decodeStrict(args,&input);err!=nil{return nil,err}
		if input.MemoryID=="" || input.IdempotencyKey=="" {return nil,errors.New("memory_id and idempotency_key are required")}
		memory,err:=s.api.GetMemory(ctx,domain.MemoryID(input.MemoryID));if err!=nil{return nil,err}
		if !p.CanRead(memory.Scope) || !p.CanWrite(memory.Scope) {return nil,errors.New("memory not found")}
		return s.api.DeleteMemory(ctx,domain.MemoryID(input.MemoryID),input.IdempotencyKey)
	default:
		return nil,fmt.Errorf("unknown tool %q",name)
	}
}

func decodeStrict(data json.RawMessage,target any) error {
	decoder:=json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(target);err!=nil{return err}
	var trailing any
	if err:=decoder.Decode(&trailing);!errors.Is(err,io.EOF) {
		if err==nil{return errors.New("unexpected trailing JSON value")}
		return err
	}
	return nil
}
