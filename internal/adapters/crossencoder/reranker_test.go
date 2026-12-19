package crossencoder

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hippora/internal/core/domain"
)

func fakeServer(t *testing.T, scoresByContent map[string]float64) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rerank" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Query      string   `json:"query"`
			Candidates []string `json:"candidates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		scores := make([]float64, len(req.Candidates))
		for i, c := range req.Candidates {
			scores[i] = scoresByContent[c]
		}
		json.NewEncoder(w).Encode(map[string]any{"scores": scores})
	}))
}

func TestRerankerOrdersByScoreAndKeepsAll(t *testing.T) {
	srv := fakeServer(t, map[string]float64{"a": 0.1, "b": 0.9, "c": 0.5})
	defer srv.Close()
	r, err := New(Options{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	cands := []domain.Memory{{ID: "1", Content: "a"}, {ID: "2", Content: "b"}, {ID: "3", Content: "c"}}
	got, err := r.Rerank(context.Background(), "q", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != "2" || got[1] != "3" || got[2] != "1" {
		t.Fatalf("order = %v", got)
	}
}

func TestRerankerEmptyAndInvalidConfig(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("empty base URL must fail")
	}
	r, _ := New(Options{BaseURL: "http://127.0.0.1:1"})
	got, err := r.Rerank(context.Background(), "q", nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty candidates: %v %v", got, err)
	}
}
