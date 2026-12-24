package locomocore

import (
	"context"
	"math"
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type fakeVec []float64

func (v fakeVec) Similarity(o ports.Vector) float64 {
	w, ok := o.(fakeVec)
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

type fakeEmbedder struct{}

func (fakeEmbedder) ID() string { return "fake-rerank-v1" }
func (fakeEmbedder) Embed(_ context.Context, text string) (ports.Vector, error) {
	switch text {
	case "alpha":
		return fakeVec{1, 0, 0}, nil
	case "beta":
		return fakeVec{0, 1, 0}, nil
	case "gamma":
		return fakeVec{0, 0, 1}, nil
	}
	return fakeVec{0.5, 0.5, 0.5}, nil
}
func (fakeEmbedder) MarshalVector(v ports.Vector) ([]byte, error) { return nil, nil }
func (fakeEmbedder) UnmarshalVector([]byte) (ports.Vector, error) { return fakeVec{0, 0, 1}, nil }

func TestVectorCosineRerankerOrdersByCosineAndKeepsAllIDs(t *testing.T) {
	r, err := NewVectorCosineReranker(fakeEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	cands := []domain.Memory{
		{ID: "m-beta", Content: "beta"},
		{ID: "m-alpha", Content: "alpha"},
		{ID: "m-gamma", Content: "gamma"},
	}
	ids, err := r.Rerank(context.Background(), "alpha", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 || ids[0] != "m-alpha" || ids[1] != "m-beta" || ids[2] != "m-gamma" {
		t.Fatalf("rerank order = %v, want alpha,beta,gamma", ids)
	}
}
