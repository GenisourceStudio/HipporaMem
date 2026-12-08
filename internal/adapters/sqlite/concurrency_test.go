package sqlite

import (
	"context"
	"sync"
	"testing"

	"hippora/internal/domain"
)

// TestInMemoryConcurrentAccess is a regression test for the ":memory:" pooling
// trap: each new connection to ":memory:" opens a SEPARATE empty database, so a
// multi-connection pool made concurrent queries fail with
// "no such table: memories". Open() now pins in-memory databases to one
// connection.
func TestInMemoryConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Seed one memory so FTS and the canonical table both have content.
	m := &domain.Memory{
		ID: "m1", AgentID: "a", ProjectID: "p",
		Content: "hello world", NormalizedContent: "hello world",
		CognitiveType: "semantic", ContentCategory: "project_fact",
		Status: domain.StatusActive, Confidence: 0.9, Importance: 0.8, CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, m); err != nil {
		t.Fatal(err)
	}

	// Hammer the store from several goroutines.
	const workers, iters = 8, 20
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				if _, err := store.Memories().Search(ctx, "hello", domain.SearchFilter{AgentID: "a", ProjectID: "p"}, 5); err != nil {
					errCh <- err
					return
				}
				if _, err := store.Memories().Get(ctx, "m1"); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent access failed: %v", err)
	}
}

// TestIsInMemory covers the path detection.
func TestIsInMemory(t *testing.T) {
	cases := map[string]bool{
		":memory:":              true,
		"file::memory:":         true,
		"file:x?mode=memory":    true,
		"/tmp/x.db":             false,
		"data/hippora.db":       false,
	}
	for path, want := range cases {
		if got := isInMemory(path); got != want {
			t.Errorf("isInMemory(%q) = %v, want %v", path, got, want)
		}
	}
}
