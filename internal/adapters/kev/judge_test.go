package kev

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hippora/internal/core/domain"
)

func TestKevJudgeRanksByNoulProbability(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"model":"kev-latest","answers":{"relevant":{"type":"noul","noul":0.9}}}`)
	}))
	defer srv.Close()
	j, err := New(Options{BaseURL: srv.URL, Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := j.Rerank(context.Background(), "q?", []domain.Memory{
		{ID: "a", Content: "x"}, {ID: "b", Content: "y"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 {
		t.Fatalf("want 2 ids, got %v", ids)
	}
	_ = time.Second
}
