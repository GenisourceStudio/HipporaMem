package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

func TestVectorIndexerRebuildsFromCanonicalMemories(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	memory := &domain.Memory{
		ID:                domain.ID("rebuild-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "The user prefers concise technical explanations.",
		NormalizedContent: "the user prefers concise technical explanations.",
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	deleted := *memory
	deleted.ID = domain.ID("deleted-rebuild-memory")
	deleted.Status = domain.StatusDeleted
	if err := store.Memories().Create(ctx, &deleted); err != nil {
		t.Fatalf("create deleted memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	index := lexvec.NewIndex()
	indexer := NewVectorIndexer(embedder, index)

	count, err := indexer.Rebuild(ctx, store)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if count != 1 {
		t.Fatalf("indexed count = %d, want 1", count)
	}

	query, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed query: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search vector index: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("vector hits = %+v, want only %s", hits, memory.ID)
	}
}


// TestVectorIndexerRebuildRefreshesExistingPersistentVectors verifies that a
// stale persisted vector is replaced from canonical memory content. This can
// happen when a best-effort write after a memory update previously failed.
func TestVectorIndexerRebuildRefreshesExistingPersistentVectors(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	memory := &domain.Memory{
		ID:                domain.ID("rebuild-refresh-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "obsolete zebra quasar",
		NormalizedContent: "obsolete zebra quasar",
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create persistent index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)

	oldVector, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed old content: %v", err)
	}
	if err := index.Put(ctx, memory.ID, oldVector); err != nil {
		t.Fatalf("store old vector: %v", err)
	}

	memory.Content = "replacement xylophone nebula"
	memory.NormalizedContent = "replacement xylophone nebula"
	if err := store.Memories().Update(ctx, memory); err != nil {
		t.Fatalf("update canonical memory: %v", err)
	}

	count, err := indexer.Rebuild(ctx, store)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if count != 1 {
		t.Fatalf("refreshed count = %d, want 1", count)
	}

	query, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed updated content: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search refreshed index: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("vector hits = %+v, want refreshed memory %s", hits, memory.ID)
	}
}


// blockingLexvecEmbedder pauses the first embedding for one text so a test can
// deterministically interleave a stale rebuild with a newer memory update.
type blockingLexvecEmbedder struct {
	base      *lexvec.Embedder
	blockText string
	started   chan struct{}
	release   chan struct{}
	once      sync.Once
}

func (e *blockingLexvecEmbedder) ID() string { return e.base.ID() }

func (e *blockingLexvecEmbedder) Embed(ctx context.Context, text string) (storage.Vector, error) {
	var waitErr error
	if text == e.blockText {
		e.once.Do(func() {
			close(e.started)
			select {
			case <-e.release:
			case <-ctx.Done():
				waitErr = ctx.Err()
			}
		})
	}
	if waitErr != nil {
		return nil, waitErr
	}
	return e.base.Embed(ctx, text)
}

func (e *blockingLexvecEmbedder) MarshalVector(vector storage.Vector) ([]byte, error) {
	return e.base.MarshalVector(vector)
}

func (e *blockingLexvecEmbedder) UnmarshalVector(data []byte) (storage.Vector, error) {
	return e.base.UnmarshalVector(data)
}

func TestVectorIndexerRebuildDoesNotOverwriteConcurrentUpdate(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	oldContent := "old vector source content"
	newContent := "new vector current content"
	memory := &domain.Memory{
		ID:                domain.ID("rebuild-concurrent-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           oldContent,
		NormalizedContent: oldContent,
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	embedder := &blockingLexvecEmbedder{
		base:      lexvec.NewEmbedder(),
		blockText: oldContent,
		started:   make(chan struct{}),
		release:   make(chan struct{}),
	}
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create persistent index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)

	rebuildDone := make(chan error, 1)
	go func() {
		_, err := indexer.Rebuild(ctx, store)
		rebuildDone <- err
	}()
	select {
	case <-embedder.started:
	case <-time.After(5 * time.Second):
		t.Fatal("rebuild did not reach the blocked old embedding")
	}

	memory.Content = newContent
	memory.NormalizedContent = newContent
	memory.CurrentVersion = 2
	if err := store.Memories().Update(ctx, memory); err != nil {
		t.Fatalf("update canonical memory: %v", err)
	}
	if err := indexer.IndexMemory(ctx, memory); err != nil {
		t.Fatalf("index updated memory: %v", err)
	}

	close(embedder.release)
	select {
	case err := <-rebuildDone:
		if err != nil {
			t.Fatalf("rebuild after concurrent update: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("rebuild did not finish")
	}

	query, err := embedder.base.Embed(ctx, newContent)
	if err != nil {
		t.Fatalf("embed current content: %v", err)
	}
	hits, err := index.Search(ctx, query, 10, 0.15)
	if err != nil {
		t.Fatalf("search current vector: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("vector hits = %+v, want current memory %s", hits, memory.ID)
	}
}
