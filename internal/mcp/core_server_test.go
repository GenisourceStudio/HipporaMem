package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	agentruntime "hippora/internal/agent/runtime"
	appapi "hippora/internal/application"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	"hippora/internal/httpapi"
)

type coreAPIFake struct {
	recallInput coreapp.RetrievalInput
	created coreapp.CreateMemoryInput
	memory domain.Memory
	deleted bool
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
func (f *coreAPIFake) UpdateMemory(context.Context, domain.MemoryID, coreapp.UpdateMemoryInput) (coreapp.MemoryResult, error) {
	return coreapp.MemoryResult{}, errors.New("not implemented")
}
func (f *coreAPIFake) ArchiveMemory(context.Context, domain.MemoryID, string) (coreapp.MemoryResult, error) {
	return coreapp.MemoryResult{}, errors.New("not implemented")
}
func (f *coreAPIFake) RestoreMemory(context.Context, domain.MemoryID, string) (coreapp.MemoryResult, error) {
	return coreapp.MemoryResult{}, errors.New("not implemented")
}
func (f *coreAPIFake) DeleteMemory(_ context.Context, _ domain.MemoryID, _ string) (coreapp.MemoryResult, error) {
	f.deleted = true
	return coreapp.MemoryResult{Memory: f.memory}, nil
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
