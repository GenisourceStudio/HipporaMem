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


func TestVectorIndexerRebuildPrunesUnsearchablePersistentVectors(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	memories := []*domain.Memory{
		{ID: "prune-active", ScopeType: domain.ScopePersonal, Content: "active prune memory", NormalizedContent: "active prune memory", Status: domain.StatusActive, CurrentVersion: 1},
		{ID: "prune-deleted", ScopeType: domain.ScopePersonal, Content: "deleted prune memory", NormalizedContent: "deleted prune memory", Status: domain.StatusDeleted, CurrentVersion: 1},
		{ID: "prune-rejected", ScopeType: domain.ScopePersonal, Content: "rejected prune memory", NormalizedContent: "rejected prune memory", Status: domain.StatusRejected, CurrentVersion: 1},
	}
	for _, memory := range memories {
		if err := store.Memories().Create(ctx, memory); err != nil {
			t.Fatalf("create memory %s: %v", memory.ID, err)
		}
	}

	embedder := lexvec.NewEmbedder()
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create persistent index: %v", err)
	}
	vector, err := embedder.Embed(ctx, "stale vector row")
	if err != nil {
		t.Fatalf("embed stale vector: %v", err)
	}
	for _, id := range []domain.ID{memories[0].ID, memories[1].ID, memories[2].ID, "prune-orphan"} {
		if err := index.Put(ctx, id, vector); err != nil {
			t.Fatalf("put vector %s: %v", id, err)
		}
	}

	indexer := NewVectorIndexer(embedder, index)
	if _, err := indexer.Rebuild(ctx, store); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	lookup := index.(storage.VectorIndexLookup)
	for _, id := range []domain.ID{memories[1].ID, memories[2].ID, "prune-orphan"} {
		exists, err := lookup.Has(ctx, id)
		if err != nil {
			t.Fatalf("check pruned vector %s: %v", id, err)
		}
		if exists {
			t.Errorf("unsearchable vector %s remains after rebuild", id)
		}
	}
	exists, err := lookup.Has(ctx, memories[0].ID)
	if err != nil {
		t.Fatalf("check active vector: %v", err)
	}
	if !exists {
		t.Fatal("active vector was removed by rebuild cleanup")
	}
}


type countingLexvecEmbedder struct {
	base  *lexvec.Embedder
	calls int
}

func (e *countingLexvecEmbedder) ID() string { return e.base.ID() }

func (e *countingLexvecEmbedder) Embed(ctx context.Context, text string) (storage.Vector, error) {
	e.calls++
	return e.base.Embed(ctx, text)
}

func (e *countingLexvecEmbedder) MarshalVector(vector storage.Vector) ([]byte, error) {
	return e.base.MarshalVector(vector)
}

func (e *countingLexvecEmbedder) UnmarshalVector(data []byte) (storage.Vector, error) {
	return e.base.UnmarshalVector(data)
}

func TestVectorIndexerRebuildSkipsCurrentPersistentVectors(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	memory := &domain.Memory{
		ID: "rebuild-current-vector", ScopeType: domain.ScopePersonal,
		Content: "first version of this memory", NormalizedContent: "first version of this memory",
		Status: domain.StatusActive, CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	embedder := &countingLexvecEmbedder{base: lexvec.NewEmbedder()}
	index, err := sqlite.NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create persistent index: %v", err)
	}
	indexer := NewVectorIndexer(embedder, index)
	if err := indexer.IndexMemory(ctx, memory); err != nil {
		t.Fatalf("index memory: %v", err)
	}
	if embedder.calls != 1 {
		t.Fatalf("embedding calls after initial index = %d, want 1", embedder.calls)
	}

	count, err := indexer.Rebuild(ctx, store)
	if err != nil {
		t.Fatalf("rebuild current vector: %v", err)
	}
	if count != 0 {
		t.Fatalf("rebuild indexed count = %d, want 0 for a current vector", count)
	}
	if embedder.calls != 1 {
		t.Fatalf("embedding calls after no-op rebuild = %d, want 1", embedder.calls)
	}

	memory.Content = "second version after a user update"
	memory.NormalizedContent = memory.Content
	memory.CurrentVersion = 2
	if err := store.Memories().Update(ctx, memory); err != nil {
		t.Fatalf("update canonical memory: %v", err)
	}
	count, err = indexer.Rebuild(ctx, store)
	if err != nil {
		t.Fatalf("rebuild stale vector: %v", err)
	}
	if count != 1 {
		t.Fatalf("rebuild indexed count = %d, want 1 for stale vector", count)
	}
	if embedder.calls != 2 {
		t.Fatalf("embedding calls after stale rebuild = %d, want 2", embedder.calls)
	}
}
