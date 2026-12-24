package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	coreapp "hippora/internal/core/application"
	"hippora/internal/application"
	"hippora/internal/core/domain"
	agentruntime "hippora/internal/agent/runtime"
)

type coreAPIFake struct {
	created int
	updated int
	deleted int
	recalled int
	memory domain.Memory
	recallInput coreapp.RetrievalInput
}

func (f *coreAPIFake) CreateMemory(_ context.Context,input coreapp.CreateMemoryInput)(coreapp.MemoryResult,error) {
	f.created++
	return coreapp.MemoryResult{Memory:domain.Memory{ID:"created",Type:input.Type,Content:input.Content,Scope:input.Scope,Status:domain.MemoryActive}},nil
}
func (f *coreAPIFake) GetMemory(context.Context,domain.MemoryID)(domain.Memory,error) { return f.memory,nil }
func (f *coreAPIFake) UpdateMemory(_ context.Context,_ domain.MemoryID,_ coreapp.UpdateMemoryInput)(coreapp.MemoryResult,error) {
	f.updated++
	return coreapp.MemoryResult{Memory:f.memory},nil
}
func (f *coreAPIFake) ArchiveMemory(context.Context,domain.MemoryID,string)(coreapp.MemoryResult,error) {
	return coreapp.MemoryResult{Memory:f.memory},nil
}
func (f *coreAPIFake) RestoreMemory(context.Context,domain.MemoryID,string)(coreapp.MemoryResult,error) {
	return coreapp.MemoryResult{Memory:f.memory},nil
}
func (f *coreAPIFake) DeleteMemory(context.Context,domain.MemoryID,string)(coreapp.MemoryResult,error) {
	f.deleted++
	return coreapp.MemoryResult{Memory:f.memory},nil
}
func (f *coreAPIFake) IngestEvent(_ context.Context, _ application.IngestEventInput) (application.IngestEventResult, error) {
	return application.IngestEventResult{Status: "processed"}, nil
}

func (f *coreAPIFake) Recall(_ context.Context,input coreapp.RetrievalInput)(coreapp.RetrievalResult,error) {
	f.recalled++
	f.recallInput=input
	return coreapp.RetrievalResult{},nil
}
func (f *coreAPIFake) Sync(context.Context)([]agentruntime.SessionSyncResult,error) { return nil,nil }

func coreTestPrincipal(read,write []domain.Scope) Principal {
	return Principal{Subject:"test-agent",ReadableScopes:read,WritableScopes:write}
}

func TestCoreServerFailsClosedWithoutAuthorizer(t *testing.T) {
	api:=&coreAPIFake{}
	server:=NewCore(api,nil,nil)
	request:=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"hello"}`))
	response:=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusUnauthorized { t.Fatalf("status=%d, want 401",response.Code) }
	if api.recalled!=0 { t.Fatal("Core API was called without authorization") }
}

func TestCoreRecallUsesOnlyPrincipalReadableScopes(t *testing.T) {
	projectA:=domain.Scope{Type:domain.ScopeProject,ID:"project-a"}
	api:=&coreAPIFake{}
	authorizer:=testAuthorizer{principal:coreTestPrincipal([]domain.Scope{{Type:domain.ScopePersonal},projectA},nil)}
	server:=NewCore(api,authorizer,nil)
	request:=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"design","visible_scopes":[{"type":"project","id":"project-b"}]}`))
	response:=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusBadRequest { t.Fatalf("status=%d, want 400 because caller cannot submit scopes",response.Code) }
	if api.recalled!=0 { t.Fatal("Core API called with caller-supplied scope input") }

	request=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"design"}`))
	response=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusOK { t.Fatalf("status=%d body=%s",response.Code,response.Body.String()) }
	if api.recalled!=1 { t.Fatalf("recall calls=%d, want 1",api.recalled) }
	if len(api.recallInput.VisibleScopes)!=2 || api.recallInput.VisibleScopes[1]!=projectA {
		t.Fatalf("visible scopes=%v, want principal grants",api.recallInput.VisibleScopes)
	}
}

func TestCoreCreateRequiresExplicitWriteGrant(t *testing.T) {
	personal:=domain.Scope{Type:domain.ScopePersonal}
	api:=&coreAPIFake{}
	authorizer:=testAuthorizer{principal:coreTestPrincipal([]domain.Scope{personal},nil)}
	server:=NewCore(api,authorizer,nil)
	request:=httptest.NewRequest(http.MethodPost,"/api/v2/memories",strings.NewReader(`{"type":"fact","content":"private fact","scope":{"type":"personal"}}`))
	response:=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusForbidden { t.Fatalf("status=%d, want 403 body=%s",response.Code,response.Body.String()) }
	if api.created!=0 { t.Fatal("CreateMemory called without write grant") }
}

func TestCoreMemoryIDReadAndMutationAreScopeChecked(t *testing.T) {
	projectA:=domain.Scope{Type:domain.ScopeProject,ID:"project-a"}
	projectB:=domain.Scope{Type:domain.ScopeProject,ID:"project-b"}
	api:=&coreAPIFake{memory:domain.Memory{ID:"memory-1",Type:"fact",Content:"secret",Scope:projectB,Status:domain.MemoryActive}}
	authorizer:=testAuthorizer{principal:coreTestPrincipal([]domain.Scope{projectA},[]domain.Scope{projectA})}
	server:=NewCore(api,authorizer,nil)

	request:=httptest.NewRequest(http.MethodGet,"/api/v2/memories/memory-1",nil)
	response:=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusNotFound { t.Fatalf("out-of-scope GET status=%d, want 404",response.Code) }

	api.memory.Scope=projectA
	request=httptest.NewRequest(http.MethodPatch,"/api/v2/memories/memory-1",strings.NewReader(`{"content":"updated"}`))
	response=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusOK { t.Fatalf("in-scope PATCH status=%d body=%s",response.Code,response.Body.String()) }
	if api.updated!=1 { t.Fatalf("update calls=%d, want 1",api.updated) }

	api.memory.Scope=projectB
	request=httptest.NewRequest(http.MethodPatch,"/api/v2/memories/memory-1",strings.NewReader(`{"content":"unauthorized"}`))
	response=httptest.NewRecorder()
	server.ServeHTTP(response,request)
	if response.Code!=http.StatusNotFound { t.Fatalf("out-of-scope PATCH status=%d, want 404",response.Code) }
	if api.updated!=1 { t.Fatal("out-of-scope mutation reached Core API") }
}
