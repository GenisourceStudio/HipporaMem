package vectorreranker

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type fakeVector []float64

func (v fakeVector) Similarity(other ports.Vector) float64 {
	w, ok := other.(fakeVector)
	if !ok || len(w) != len(v) {
		return 0
	}
	var dot, a, b float64
	for i := range v {
		dot += v[i] * w[i]
		a += v[i] * v[i]
		b += w[i] * w[i]
	}
	if a == 0 || b == 0 {
		return 0
	}
	return dot / (math.Sqrt(a) * math.Sqrt(b))
}

type fakeEmbedder struct {
	calls int
	fail  error
	block chan struct{}
	delay time.Duration
	vec   map[string]fakeVector
}

func (f *fakeEmbedder) ID() string                                   { return "fake-vector-reranker-v1" }
func (f *fakeEmbedder) MarshalVector(ports.Vector) ([]byte, error)   { return nil, nil }
func (f *fakeEmbedder) UnmarshalVector([]byte) (ports.Vector, error) { return fakeVector{1, 0}, nil }
func (f *fakeEmbedder) Embed(ctx context.Context, text string) (ports.Vector, error) {
	f.calls++
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.fail != nil {
		return nil, f.fail
	}
	if v, ok := f.vec[text]; ok {
		return v, nil
	}
	return fakeVector{0.5, 0.5}, nil
}

func candidates() []domain.Memory {
	return []domain.Memory{
		{ID: "m-beta", Content: "beta"},
		{ID: "m-alpha", Content: "alpha"},
		{ID: "m-gamma", Content: "gamma"},
	}
}

func TestCosineRerankerOrdersByCosineAndReturnsAllIDsOnce(t *testing.T) {
	emb := &fakeEmbedder{vec: map[string]fakeVector{
		"alpha": {1, 0}, "beta": {0, 1}, "gamma": {0, 0},
	}}
	r, err := New(emb, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := r.Rerank(context.Background(), "alpha", candidates())
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 || ids[0] != "m-alpha" || ids[1] != "m-beta" || ids[2] != "m-gamma" {
		t.Fatalf("order = %v, want alpha,beta,gamma", ids)
	}
	seen := map[domain.MemoryID]bool{}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("duplicate ID in output: %q", id)
		}
		seen[id] = true
	}
}

func TestCosineRerankerEmptyCandidatesDoesNotEmbed(t *testing.T) {
	emb := &fakeEmbedder{}
	r, _ := New(emb, Options{})
	ids, err := r.Rerank(context.Background(), "q", nil)
	if err != nil || len(ids) != 0 {
		t.Fatalf("got %v err %v", ids, err)
	}
	if emb.calls != 0 {
		t.Fatalf("empty candidate set must not call embedder, calls=%d", emb.calls)
	}
}

func TestCosineRerankerPropagatesEmbedderErrors(t *testing.T) {
	emb := &fakeEmbedder{fail: errors.New("provider down")}
	r, _ := New(emb, Options{})
	if _, err := r.Rerank(context.Background(), "q", candidates()); err == nil {
		t.Fatal("embedder error must propagate, not be swallowed")
	}
}

func TestCosineRerankerTimeout(t *testing.T) {
	emb := &fakeEmbedder{block: make(chan struct{})}
	defer close(emb.block)
	r, err := New(emb, Options{Timeout: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = r.Rerank(context.Background(), "q", candidates())
	if err == nil {
		t.Fatal("blocked embedder must time out")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
}

func TestCosineRerankerRejectsDuplicateCandidateIDs(t *testing.T) {
	emb := &fakeEmbedder{}
	r, _ := New(emb, Options{})
	cands := []domain.Memory{{ID: "same", Content: "a"}, {ID: "same", Content: "b"}}
	if _, err := r.Rerank(context.Background(), "q", cands); err == nil {
		t.Fatal("duplicate candidate IDs must be rejected")
	}
}

func TestCosineRerankerRequiresEmbedderWithID(t *testing.T) {
	if _, err := New(nil, Options{}); err == nil {
		t.Fatal("nil embedder must fail")
	}
	if _, err := New(&fakeEmbedder{}, Options{}); err != nil {
		t.Fatalf("valid embedder rejected: %v", err)
	}
}

func TestCosineRerankerZeroValueRejects(t *testing.T) {
	var r CosineReranker
	if _, err := r.Rerank(context.Background(), "q", candidates()); err == nil {
		t.Fatal("zero-value reranker must reject")
	}
}
