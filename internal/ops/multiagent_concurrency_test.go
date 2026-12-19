package ops

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// TestMultiAgentConcurrencyNoCorruption is the AGT-008 acceptance evidence:
// several agents write concurrently into distinct agent_private and shared
// project scopes, duplicate sync replays the same idempotency key from
// multiple goroutines, and lock contention must never corrupt data.
func TestMultiAgentConcurrencyNoCorruption(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "multiagent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := coreapp.NewMemoryService(store, nil)

	agents := []string{"agent-a", "agent-b", "agent-c"}
	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	for _, agent := range agents {
		agent := agent
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				key := fmt.Sprintf("%s-private-%d", agent, i)
				_, err := svc.Create(ctx, coreapp.CreateMemoryInput{
					Type: "project_fact", Content: fmt.Sprintf("%s private fact %d", agent, i),
					Scope:      domain.Scope{Type: domain.ScopeAgentPrivate, ID: agent},
					Importance: .5, Confidence: .8, IdempotencyKey: key,
				})
				if err != nil {
					errCh <- fmt.Errorf("%s private create: %w", agent, err)
					return
				}
			}
		}()
	}
	// Duplicate sync: the same idempotency key replayed concurrently by 3 agents.
	for _, agent := range agents {
		agent := agent
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				_, err := svc.Create(ctx, coreapp.CreateMemoryInput{
					Type: "project_fact", Content: "shared duplicate-sync fact",
					Scope:      domain.Scope{Type: domain.ScopeProject, ID: "shared-project"},
					Importance: .5, Confidence: .8, IdempotencyKey: fmt.Sprintf("dupe-sync-%d", i),
				})
				if err != nil {
					errCh <- fmt.Errorf("%s duplicate sync: %w", agent, err)
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent write error: %v", err)
	}

	// Duplicate sync must create exactly one Memory per idempotency key.
	memories, err := store.SearchMemories(ctx, domain.MemorySearchRequest{Query: "shared duplicate-sync fact",
		VisibleScopes: []domain.Scope{{Type: domain.ScopeProject, ID: "shared-project"}}, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(memories) != 5 {
		t.Fatalf("duplicate sync produced %d memories, want 5", len(memories))
	}

	// Per-agent private isolation + integrity: no cross-agent leakage, no corruption.
	for _, agent := range agents {
		own, err := store.SearchMemories(ctx, domain.MemorySearchRequest{Query: "private fact",
			VisibleScopes: []domain.Scope{{Type: domain.ScopeAgentPrivate, ID: agent}}, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if len(own) != 10 {
			t.Fatalf("%s private memories = %d, want 10", agent, len(own))
		}
		for _, m := range own {
			if m.Scope.ID != agent {
				t.Fatalf("cross-agent leak: %+v", m.Scope)
			}
		}
	}
	audit, err := sqlitecore.AuditIntegrity(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if !audit.OK {
		t.Fatalf("integrity audit failed: %+v", audit.Findings)
	}
}
