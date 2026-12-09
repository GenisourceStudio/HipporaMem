package app

import (
	"context"
	"errors"
	"testing"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

func TestScopedMemoryOperations(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	svc := NewMemoryService(store, UUID, nil)

	global, err := svc.Create(ctx, CreateMemoryInput{
		Scope: Scope{Type: domain.ScopePersonal, AgentID: "agent-a"},
		Content: "shared personal memory", CognitiveType: "semantic", ContentCategory: "user_preference",
	})
	if err != nil { t.Fatalf("create global: %v", err) }

	project, err := svc.Create(ctx, CreateMemoryInput{
		Scope: Scope{Type: domain.ScopeProject, AgentID: "agent-a", ProjectID: "project-1"},
		Content: "project memory", CognitiveType: "semantic", ContentCategory: "project_fact",
	})
	if err != nil { t.Fatalf("create project: %v", err) }

	private, err := svc.Create(ctx, CreateMemoryInput{
		Scope: Scope{Type: domain.ScopeAgentPrivate, AgentID: "agent-a"},
		Content: "private memory", CognitiveType: "semantic", ContentCategory: "note",
	})
	if err != nil { t.Fatalf("create private: %v", err) }

	agentB := Scope{AgentID: "agent-b", ProjectID: "project-1"}
	if _, err := svc.GetScoped(ctx, global.ID, agentB); err != nil {
		t.Errorf("agent B should read personal memory: %v", err)
	}
	if _, err := svc.GetScoped(ctx, project.ID, agentB); err != nil {
		t.Errorf("agent B should read same-project memory: %v", err)
	}
	if _, err := svc.GetScoped(ctx, project.ID, Scope{AgentID: "agent-b", ProjectID: "project-2"}); err == nil {
		t.Error("agent B unexpectedly read a memory from another project")
	}
	if _, err := svc.GetScoped(ctx, private.ID, agentB); err == nil {
		t.Error("agent B unexpectedly read agent A's private memory")
	} else {
		var nf *storage.ErrNotFound
		if !errors.As(err, &nf) { t.Errorf("private read error = %v, want not found", err) }
	}

	replacement := "unauthorized replacement"
	if _, err := svc.UpdateScoped(ctx, private.ID, agentB, UpdateInput{Content: &replacement}); err == nil {
		t.Error("agent B unexpectedly updated agent A's private memory")
	}
	if err := svc.DeleteScoped(ctx, private.ID, agentB); err == nil {
		t.Error("agent B unexpectedly deleted agent A's private memory")
	}

	// The designated agent retains direct access.
	agentA := Scope{AgentID: "agent-a"}
	if _, err := svc.GetScoped(ctx, private.ID, agentA); err != nil {
		t.Errorf("agent A should read its private memory: %v", err)
	}
	if err := svc.DeleteScoped(ctx, private.ID, agentA); err != nil {
		t.Errorf("agent A should delete its private memory: %v", err)
	}
}
