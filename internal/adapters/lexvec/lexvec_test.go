package lexvec

import (
	"context"
	"testing"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

func TestEmbedSimilarity(t *testing.T) {
	e := NewEmbedder()
	ctx := context.Background()

	v1, _ := e.Embed(ctx, "Hippora Desktop 使用 SQLite 数据库")
	v2, _ := e.Embed(ctx, "Hippora Desktop 采用 SQLite 作为数据库")
	v3, _ := e.Embed(ctx, "用户偏好极简界面设计")

	simSame := v1.Similarity(v2)
	simDiff := v1.Similarity(v3)

	if simSame <= simDiff {
		t.Errorf("similar texts should score higher: same=%v diff=%v", simSame, simDiff)
	}
	if simSame <= 0 {
		t.Errorf("similar texts should have positive similarity, got %v", simSame)
	}
}

func TestIndexSearch(t *testing.T) {
	e := NewEmbedder()
	ix := NewIndex()
	ctx := context.Background()

	a, _ := e.Embed(ctx, "项目使用 SQLite 数据库")
	b, _ := e.Embed(ctx, "用户偏好极简界面")
	_ = ix.Put(ctx, domain.ID("m1"), a)
	_ = ix.Put(ctx, domain.ID("m2"), b)

	q, _ := e.Embed(ctx, "数据库是什么")
	ids, err := ix.Search(ctx, q, 2, 0.0)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(ids) == 0 {
		t.Fatal("expected results")
	}
	if ids[0].MemoryID != domain.ID("m1") {
		t.Errorf("top result = %v, want m1", ids[0].MemoryID)
	}
}

func TestIndexDelete(t *testing.T) {
	e := NewEmbedder()
	ix := NewIndex()
	ctx := context.Background()

	a, _ := e.Embed(ctx, "需要删除的内容")
	_ = ix.Put(ctx, domain.ID("m1"), a)
	_ = ix.Delete(ctx, domain.ID("m1"))

	q, _ := e.Embed(ctx, "需要删除的内容")
	ids, _ := ix.Search(ctx, q, 10, 0.0)
	for _, id := range ids {
		if id.MemoryID == domain.ID("m1") {
			t.Errorf("deleted memory still in index")
		}
	}
}

func TestVectorCodecRoundTrip(t *testing.T) {
	embedder := NewEmbedder()
	original, err := embedder.Embed(context.Background(), "Hippora shares personal memories across local agents.")
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	encoded, err := embedder.MarshalVector(original)
	if err != nil {
		t.Fatalf("marshal vector: %v", err)
	}
	decoded, err := embedder.UnmarshalVector(encoded)
	if err != nil {
		t.Fatalf("unmarshal vector: %v", err)
	}
	if score := original.Similarity(decoded); score < 0.999999 {
		t.Fatalf("round-trip similarity = %f, want approximately 1", score)
	}
}


type incompatibleLexVector struct{}

func (incompatibleLexVector) Similarity(storage.Vector) float64 { return 0 }

func TestIndexSearchRejectsIncompatibleQueryVector(t *testing.T) {
	ctx := context.Background()
	embedder := NewEmbedder()
	index := NewIndex()
	vector, err := embedder.Embed(ctx, "a stored lexical vector")
	if err != nil {
		t.Fatalf("embed stored vector: %v", err)
	}
	if err := index.Put(ctx, domain.ID("lexical-memory"), vector); err != nil {
		t.Fatalf("put vector: %v", err)
	}

	if _, err := index.Search(ctx, incompatibleLexVector{}, 10, 0); err == nil {
		t.Fatal("search should reject a vector from an incompatible embedding space")
	}
}


func TestIndexPutRejectsIncompatibleVector(t *testing.T) {
	index := NewIndex()
	if err := index.Put(context.Background(), domain.ID("bad-vector"), incompatibleLexVector{}); err == nil {
		t.Fatal("put should reject a vector from an incompatible embedding space")
	}
}
