package ollama

import (
	"context"
	"os"
	"testing"

	"hippora/internal/domain"
)

// newTestEmbedder returns an Embedder against the local Ollama server, or
// skips the test when no server/model is available. Set HIPPORA_OLLAMA_TEST=1
// to run these (they need a live server).
func newTestEmbedder(t *testing.T) *Embedder {
	t.Helper()
	if os.Getenv("HIPPORA_OLLAMA_TEST") == "" {
		t.Skip("set HIPPORA_OLLAMA_TEST=1 to run tests against a live Ollama server")
	}
	return NewEmbedder(Options{})
}

func TestEmbedProducesDenseVector(t *testing.T) {
	e := newTestEmbedder(t)
	ctx := context.Background()

	vec, err := e.Embed(ctx, "When did Melanie paint a sunrise?")
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	dv, ok := vec.(denseVector)
	if !ok {
		t.Fatalf("expected denseVector, got %T", vec)
	}
	if len(dv) != 768 {
		t.Errorf("dim = %d, want 768 (nomic-embed-text)", len(dv))
	}
	if e.Dim() != len(dv) {
		t.Errorf("Dim() = %d, want %d", e.Dim(), len(dv))
	}
	if e.ID() == "" {
		t.Error("ID() is empty")
	}
}

func TestSemanticSimilarityOrdering(t *testing.T) {
	e := newTestEmbedder(t)
	ctx := context.Background()

	embed := func(s string) denseVector {
		v, err := e.Embed(ctx, s)
		if err != nil {
			t.Fatalf("embed %q: %v", s, err)
		}
		return v.(denseVector)
	}

	query := embed("When did Melanie paint a sunrise?")
	related := embed("Melanie: Yeah, I painted that lake sunrise last year! It's special to me.")
	unrelated := embed("Caroline: Wow! Did you see that band?")

	sRel := query.Similarity(related)
	sUn := query.Similarity(unrelated)

	t.Logf("related=%.4f unrelated=%.4f", sRel, sUn)

	// The whole point of a real embedding: the semantically related turn must
	// score higher than an unrelated one.
	if sRel <= sUn {
		t.Errorf("related similarity %.4f <= unrelated %.4f", sRel, sUn)
	}
	// Sanity bounds on cosine similarity.
	if sRel < 0.3 {
		t.Errorf("related similarity too low: %.4f", sRel)
	}
}

func TestIndexSearchRanksBySimilarity(t *testing.T) {
	e := newTestEmbedder(t)
	ctx := context.Background()
	ix := NewIndex()
	defer ix.Close()

	docs := map[string]string{
		"m-sunrise":   "Melanie: I painted that lake sunrise last year!",
		"m-band":      "Caroline: Wow! Did you see that band?",
		"m-charity":   "Melanie: I ran a charity race last Sunday.",
		"m-adoption":  "Caroline: I researched adoption agencies today.",
	}
	for id, text := range docs {
		vec, err := e.Embed(ctx, text)
		if err != nil {
			t.Fatal(err)
		}
		if err := ix.Put(ctx, domain.ID(id), vec); err != nil {
			t.Fatal(err)
		}
	}

	q, err := e.Embed(ctx, "When did Melanie paint a sunrise?")
	if err != nil {
		t.Fatal(err)
	}
	hits, err := ix.Search(ctx, q, 3, 0.0)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 {
		t.Fatalf("hits = %d, want 3", len(hits))
	}
	if string(hits[0].MemoryID) != "m-sunrise" {
		t.Errorf("top hit = %q, want m-sunrise", hits[0].MemoryID)
	}
	if hits[0].Similarity < hits[1].Similarity {
		t.Errorf("results not sorted by similarity")
	}
}

func TestVectorCodecRoundTrip(t *testing.T) {
	embedder := NewEmbedder(Options{})
	original := denseVector{0.25, -0.5, 0.75, 1.0}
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

}
