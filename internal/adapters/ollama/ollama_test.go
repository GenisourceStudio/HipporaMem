package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// newTestEmbedder returns an Embedder against the local Ollama server, or
// skips the test when no server/model is available. Set HIPPORA_OLLAMA_TEST=1
// to run these (they need a live server).
func newTestEmbedder(t *testing.T) *Embedder {
	t.Helper()
	if os.Getenv("HIPPORA_OLLAMA_TEST") == "" {
		t.Skip("set HIPPORA_OLLAMA_TEST=1 to run tests against a live Ollama server")
	}
	embedder := NewEmbedder(Options{})
	if err := embedder.Initialize(context.Background()); err != nil {
		t.Fatalf("initialize Ollama model identity: %v", err)
	}
	return embedder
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


func TestInitializeUsesOllamaManifestDigestInModelID(t *testing.T) {
	const digest = "sha256:0123456789abcdef"
	var mu sync.RWMutex
	currentDigest := digest
	embeddingCalls := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/tags":
			mu.RLock()
			value := currentDigest
			mu.RUnlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]string{{"name": "nomic-embed-text:latest", "digest": value}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/embed":
			var request struct {
				Model string `json:"model"`
				Input string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode native embed request: %v", err)
			}
			if request.Model != "nomic-embed-text" || request.Input == "" {
				t.Errorf("unexpected native embed request: %+v", request)
			}
			mu.Lock()
			embeddingCalls++
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "nomic-embed-text",
				"embeddings": [][]float64{{0.1, 0.2, 0.3}},
				"total_duration": int64(123456),
				"load_duration": int64(123),
				"prompt_eval_count": int64(2),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	embedder := NewEmbedder(Options{BaseURL: server.URL, Model: "nomic-embed-text", Timeout: time.Second})
	if embedder.IdentityReady() {
		t.Fatal("identity should not be ready before initialization")
	}
	if err := embedder.Initialize(context.Background()); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	wantID := "ollama:nomic-embed-text:latest@" + digest
	if got := embedder.ID(); got != wantID {
		t.Fatalf("ID() = %q, want %q", got, wantID)
	}
	if !embedder.IdentityReady() {
		t.Fatal("identity should be ready after initialization")
	}

	if _, err := embedder.Embed(context.Background(), "first vector"); err != nil {
		t.Fatalf("embed with initialized model: %v", err)
	}
	mu.RLock()
	calls := embeddingCalls
	mu.RUnlock()
	if calls != 1 {
		t.Fatalf("embedding calls = %d, want 1", calls)
	}

	mu.Lock()
	currentDigest = "sha256:fedcba9876543210"
	mu.Unlock()
	if _, err := embedder.Embed(context.Background(), "must not use changed model"); err == nil {
		t.Fatal("embed should fail when the configured tag points to a different digest")
	} else if !strings.Contains(err.Error(), "digest changed") {
		t.Fatalf("embed error = %v, want digest-changed error", err)
	}
	mu.RLock()
	calls = embeddingCalls
	mu.RUnlock()
	if calls != 2 {
		t.Fatalf("embedding calls after digest change = %d, want 2 (the changed result must be rejected)", calls)
	}
}

func TestInitializeRejectsModelWithoutInstalledTag(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]string{{"name": "other-model:latest", "digest": "sha256:other"}},
		})
	}))
	defer server.Close()

	embedder := NewEmbedder(Options{BaseURL: server.URL, Model: "nomic-embed-text"})
	if err := embedder.Initialize(context.Background()); err == nil {
		t.Fatal("initialize should fail when the configured model is not installed")
	}
	if embedder.IdentityReady() {
		t.Fatal("identity must remain unresolved when initialization fails")
	}
}

func TestEmbedRequiresResolvedModelIdentity(t *testing.T) {
	embedder := NewEmbedder(Options{})
	if _, err := embedder.Embed(context.Background(), "text"); err == nil || !strings.Contains(err.Error(), "identity is unresolved") {
		t.Fatalf("Embed error = %v, want unresolved identity error", err)
	}
}


type incompatibleOllamaVector struct{}

func (incompatibleOllamaVector) Similarity(storage.Vector) float64 { return 0 }

func TestIndexSearchRejectsIncompatibleQueryVector(t *testing.T) {
	index := NewIndex()
	if err := index.Put(context.Background(), domain.ID("ollama-memory"), denseVector{1, 0, 0}); err != nil {
		t.Fatalf("put vector: %v", err)
	}

	if _, err := index.Search(context.Background(), incompatibleOllamaVector{}, 10, 0); err == nil {
		t.Fatal("search should reject a vector from an incompatible embedding space")
	}
}


func TestIndexPutRejectsIncompatibleVector(t *testing.T) {
	index := NewIndex()
	if err := index.Put(context.Background(), domain.ID("bad-vector"), incompatibleOllamaVector{}); err == nil {
		t.Fatal("put should reject a vector from an incompatible embedding space")
	}
}


func TestEmbedRejectsMultipleNativeEmbeddingsForSingleInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name":"nomic-embed-text:latest","digest":"sha256:fixed"}}})
		case "/api/embed":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model":"nomic-embed-text",
				"embeddings":[][]float64{{1,0},{0,1}},
			})
		default:
			http.NotFound(w,r)
		}
	}))
	defer server.Close()
	embedder:=NewEmbedder(Options{BaseURL:server.URL,Model:"nomic-embed-text"})
	if err:=embedder.Initialize(context.Background());err!=nil{t.Fatal(err)}
	if _,err:=embedder.Embed(context.Background(),"single input");err==nil||!strings.Contains(err.Error(),"2 embeddings"){
		t.Fatalf("Embed error=%v, want multiple embedding response error",err)
	}
}
