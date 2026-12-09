package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

func TestVectorIndexIsSharedAcrossStoreInstances(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "shared", "hippora.db")

	storeA, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store A: %v", err)
	}
	defer storeA.Close()

	storeB, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store B: %v", err)
	}
	defer storeB.Close()

	memory := &domain.Memory{
		ID:                domain.ID("shared-vector-memory"),
		ScopeType:         domain.ScopePersonal,
		AgentID:           "agent-a",
		CognitiveType:     "semantic",
		ContentCategory:   "user_preference",
		Content:           "The user prefers concise technical explanations.",
		NormalizedContent: "the user prefers concise technical explanations.",
		Status:            domain.StatusActive,
		CurrentVersion:    1,
	}
	if err := storeA.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	embedder := lexvec.NewEmbedder()
	indexA, err := NewVectorIndex(storeA.DB(), embedder)
	if err != nil {
		t.Fatalf("create index A: %v", err)
	}
	indexB, err := NewVectorIndex(storeB.DB(), embedder)
	if err != nil {
		t.Fatalf("create index B: %v", err)
	}

	vector, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if err := indexA.Put(ctx, memory.ID, vector); err != nil {
		t.Fatalf("put vector from process A: %v", err)
	}

	exists, err := indexB.(interface {
		Has(context.Context, domain.ID) (bool, error)
	}).Has(ctx, memory.ID)
	if err != nil {
		t.Fatalf("check vector from process B: %v", err)
	}
	if !exists {
		t.Fatal("process B cannot see vector written by process A")
	}

	hits, err := indexB.Search(ctx, vector, 10, 0.15)
	if err != nil {
		t.Fatalf("search from process B: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != memory.ID {
		t.Fatalf("process B hits = %+v, want memory %s", hits, memory.ID)
	}

	if err := indexB.Delete(ctx, memory.ID); err != nil {
		t.Fatalf("delete vector from process B: %v", err)
	}
	hits, err = indexA.Search(ctx, vector, 10, 0.15)
	if err != nil {
		t.Fatalf("search after delete from process A: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("process A still sees deleted vector: %+v", hits)
	}
}


// dimensionTestVector and dimensionTestCodec provide a small vector
// implementation for exercising dimension validation in the SQLite adapter.
type dimensionTestVector []float64

func (v dimensionTestVector) Dimension() int { return len(v) }

func (v dimensionTestVector) Similarity(other storage.Vector) float64 {
	o, ok := other.(dimensionTestVector)
	if !ok || len(v) != len(o) {
		return 0
	}
	return 1
}

type dimensionTestCodec struct{}

func (dimensionTestCodec) MarshalVector(vector storage.Vector) ([]byte, error) {
	value, ok := vector.(dimensionTestVector)
	if !ok {
		return nil, fmt.Errorf("unexpected vector type %T", vector)
	}
	return json.Marshal(value)
}

func (dimensionTestCodec) UnmarshalVector(data []byte) (storage.Vector, error) {
	var value dimensionTestVector
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func TestVectorIndexRejectsStoredDimensionMismatch(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "dimension.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	index := &vectorIndex{db: store.DB(), modelID: "dimension-test-v1", codec: dimensionTestCodec{}}
	if err := index.Put(ctx, domain.ID("dimension-memory"), dimensionTestVector{1, 0, 0}); err != nil {
		t.Fatalf("put stored vector: %v", err)
	}

	if _, err := index.Search(ctx, dimensionTestVector{1, 0}, 10, 0); err == nil {
		t.Fatal("search should reject vectors with incompatible dimensions")
	} else if !strings.Contains(err.Error(), "vector dimension mismatch") {
		t.Fatalf("search error = %v, want dimension mismatch", err)
	}

	hits, err := index.Search(ctx, dimensionTestVector{1, 0, 0}, 10, 0)
	if err != nil {
		t.Fatalf("search with matching dimension: %v", err)
	}
	if len(hits) != 1 || hits[0].MemoryID != domain.ID("dimension-memory") {
		t.Fatalf("matching-dimension hits = %+v, want dimension-memory", hits)
	}
}


func TestPruneUnsearchableVectorsAcrossModelNamespaces(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "prune.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	embedder := lexvec.NewEmbedder()
	active := &domain.Memory{ID: "active-prune", ScopeType: domain.ScopePersonal, Content: "active memory", NormalizedContent: "active memory", Status: domain.StatusActive, CurrentVersion: 1}
	deleted := &domain.Memory{ID: "deleted-prune", ScopeType: domain.ScopePersonal, Content: "deleted memory", NormalizedContent: "deleted memory", Status: domain.StatusDeleted, CurrentVersion: 1}
	rejected := &domain.Memory{ID: "rejected-prune", ScopeType: domain.ScopePersonal, Content: "rejected memory", NormalizedContent: "rejected memory", Status: domain.StatusRejected, CurrentVersion: 1}
	for _, memory := range []*domain.Memory{active, deleted, rejected} {
		if err := store.Memories().Create(ctx, memory); err != nil {
			t.Fatalf("create memory %s: %v", memory.ID, err)
		}
	}

	current := &vectorIndex{db: store.DB(), modelID: embedder.ID(), codec: embedder}
	previous := &vectorIndex{db: store.DB(), modelID: "ollama:previous-model", codec: embedder}
	vector, err := embedder.Embed(ctx, "derived memory vector")
	if err != nil {
		t.Fatalf("embed test vector: %v", err)
	}
	for _, index := range []*vectorIndex{current, previous} {
		for _, id := range []domain.ID{active.ID, deleted.ID, rejected.ID, "orphan-prune"} {
			if err := index.Put(ctx, id, vector); err != nil {
				t.Fatalf("put %s vector for model %s: %v", id, index.modelID, err)
			}
		}
	}

	pruned, err := current.PruneUnsearchable(ctx)
	if err != nil {
		t.Fatalf("prune unsearchable vectors: %v", err)
	}
	if pruned != 6 {
		t.Fatalf("pruned rows = %d, want 6 (deleted, rejected, orphan across two models)", pruned)
	}

	for _, index := range []*vectorIndex{current, previous} {
		for _, id := range []domain.ID{deleted.ID, rejected.ID, "orphan-prune"} {
			exists, err := index.Has(ctx, id)
			if err != nil {
				t.Fatalf("check %s in model %s: %v", id, index.modelID, err)
			}
			if exists {
				t.Errorf("unsearchable vector %s remains in model %s", id, index.modelID)
			}
		}
		exists, err := index.Has(ctx, active.ID)
		if err != nil {
			t.Fatalf("check active vector in model %s: %v", index.modelID, err)
		}
		if !exists {
			t.Errorf("active vector was pruned from model %s", index.modelID)
		}
	}
}


func TestNewVectorIndexRejectsUnresolvedOllamaIdentity(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "unresolved-model.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	embedder := ollama.NewEmbedder(ollama.Options{Model: "nomic-embed-text"})
	if _, err := NewVectorIndex(store.DB(), embedder); err == nil || !strings.Contains(err.Error(), "identity is unresolved") {
		t.Fatalf("NewVectorIndex error = %v, want unresolved model identity error", err)
	}
}


type incompatibleDimensionTestVector []float64

func (v incompatibleDimensionTestVector) Dimension() int { return len(v) }

func (v incompatibleDimensionTestVector) Similarity(storage.Vector) float64 { return 0 }

func TestVectorIndexRejectsIncompatibleQueryVectorWithSameDimension(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "incompatible-query.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	index := &vectorIndex{db: store.DB(), modelID: "dimension-test-v1", codec: dimensionTestCodec{}}
	if err := index.Put(ctx, domain.ID("dimension-memory"), dimensionTestVector{1, 0, 0}); err != nil {
		t.Fatalf("put stored vector: %v", err)
	}

	// The dimensions match, but the concrete vector representation belongs to
	// a different embedding space. This must fail rather than return empty hits.
	if _, err := index.Search(ctx, incompatibleDimensionTestVector{1, 0, 0}, 10, 0); err == nil {
		t.Fatal("search should reject an incompatible query vector even when dimensions match")
	} else if !strings.Contains(err.Error(), "query vector is incompatible") {
		t.Fatalf("search error = %v, want incompatible query-vector error", err)
	}
}


func TestVectorIndexTracksCanonicalMemoryVersion(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "vector-version.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	memory := &domain.Memory{
		ID: "versioned-vector-memory", ScopeType: domain.ScopePersonal,
		Content: "versioned memory", NormalizedContent: "versioned memory",
		Status: domain.StatusActive, CurrentVersion: 3,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}
	embedder := lexvec.NewEmbedder()
	index, err := NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}

	vector, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if err := index.Put(ctx, memory.ID, vector); err != nil {
		t.Fatalf("put legacy vector: %v", err)
	}
	versionLookup := index.(storage.VectorIndexVersionLookup)
	if ok, err := versionLookup.HasVersion(ctx, memory.ID, 3); err != nil {
		t.Fatalf("check legacy vector version: %v", err)
	} else if ok {
		t.Fatal("generic Put must not claim a canonical memory version")
	}

	versioned := index.(storage.VersionedVectorIndex)
	if ok, err := versioned.PutIfCurrent(ctx, memory.ID, 3, vector); err != nil {
		t.Fatalf("put versioned vector: %v", err)
	} else if !ok {
		t.Fatal("expected versioned vector write to apply")
	}
	if ok, err := versionLookup.HasVersion(ctx, memory.ID, 3); err != nil {
		t.Fatalf("check current vector version: %v", err)
	} else if !ok {
		t.Fatal("expected vector to be marked as memory version 3")
	}
	if ok, err := versionLookup.HasVersion(ctx, memory.ID, 2); err != nil {
		t.Fatalf("check old vector version: %v", err)
	} else if ok {
		t.Fatal("vector for version 3 must not satisfy version 2")
	}
}


func TestMigrationV8AddsMemoryVersionToExistingVectorRows(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "schema-v7.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy sqlite database: %v", err)
	}
	statements := []string{
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`,
		`INSERT INTO schema_migrations (version, applied_at) VALUES (7, '2026-12-09T00:00:00Z')`,
		`CREATE TABLE memories (id TEXT PRIMARY KEY, scope_type TEXT NOT NULL)`,
		`CREATE TABLE events (id TEXT PRIMARY KEY, scope_type TEXT NOT NULL)`,
		`CREATE TABLE memory_vectors (
			memory_id TEXT NOT NULL,
			embedding_model TEXT NOT NULL,
			vector_json BLOB NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (memory_id, embedding_model)
		)`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			db.Close()
			t.Fatalf("prepare v7 schema: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open database and apply migration v8: %v", err)
	}
	defer store.Close()

	rows, err := store.DB().QueryContext(ctx, "PRAGMA table_info(memory_vectors)")
	if err != nil {
		t.Fatalf("inspect migrated memory_vectors schema: %v", err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan migrated schema: %v", err)
		}
		if name == "memory_version" {
			found = true
			if columnType != "INTEGER" || notNull != 1 || fmt.Sprint(defaultValue) != "0" {
				t.Fatalf("memory_version schema = type %s notnull %d default %v; want INTEGER NOT NULL DEFAULT 0", columnType, notNull, defaultValue)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read migrated schema: %v", err)
	}
	if !found {
		t.Fatal("migration v8 did not add memory_version")
	}
}


func TestVectorIndexTreatsZeroMemoryVersionAsUnknown(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "unknown-vector-version.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	memory := &domain.Memory{
		ID: "unknown-version-memory", ScopeType: domain.ScopePersonal,
		Content: "memory without a version", NormalizedContent: "memory without a version",
		Status: domain.StatusActive, CurrentVersion: 0,
	}
	if err := store.Memories().Create(ctx, memory); err != nil {
		t.Fatalf("create memory: %v", err)
	}
	embedder := lexvec.NewEmbedder()
	index, err := NewVectorIndex(store.DB(), embedder)
	if err != nil {
		t.Fatalf("create vector index: %v", err)
	}
	vector, err := embedder.Embed(ctx, memory.Content)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	versioned := index.(storage.VersionedVectorIndex)
	if applied, err := versioned.PutIfCurrent(ctx, memory.ID, 0, vector); err != nil {
		t.Fatalf("write unknown-version vector: %v", err)
	} else if !applied {
		t.Fatal("expected version-0 vector write to satisfy canonical version guard")
	}

	lookup := index.(storage.VectorIndexVersionLookup)
	if current, err := lookup.HasVersion(ctx, memory.ID, 0); err != nil {
		t.Fatalf("check unknown vector version: %v", err)
	} else if current {
		t.Fatal("version 0 must remain unknown and require rebuild")
	}
}
