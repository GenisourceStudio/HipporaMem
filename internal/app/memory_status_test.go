package app

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

func TestUpdateRejectsInvalidStatus(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	svc := NewMemoryService(store, UUID, nil)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	bogus := domain.LifecycleStatus("not-a-status")
	if _, err := svc.Update(ctx, m.ID, UpdateInput{Status: &bogus}); err == nil {
		t.Error("expected error for invalid status")
	}
}

func TestUpdateRejectsIllegalTransition(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	svc := NewMemoryService(store, UUID, nil)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// active -> superseded is not a direct user transition in our policy
	// (supersede happens via the resolver, not the update path). Use a clearly
	// illegal transition: move to rejected is only from rejected.
	rejected := domain.StatusRejected
	if _, err := svc.Update(ctx, m.ID, UpdateInput{Status: &rejected}); err == nil {
		t.Error("expected error for illegal transition active -> rejected")
	}
}

func TestUpdateAllowsArchived(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	svc := NewMemoryService(store, UUID, nil)
	m, err := svc.Create(ctx, CreateMemoryInput{
		Scope:           Scope{AgentID: "a", ProjectID: "p"},
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Content:         "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	archived := domain.StatusArchived
	updated, err := svc.Update(ctx, m.ID, UpdateInput{Status: &archived})
	if err != nil {
		t.Fatalf("update to archived: %v", err)
	}
	if updated.Status != domain.StatusArchived {
		t.Errorf("status = %q, want archived", updated.Status)
	}
}
