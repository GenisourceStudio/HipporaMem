package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"hippora/internal/adapters/llm"
)

func TestMakeLLMQueryPlanner(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"content":[{"type":"text","text":"{\"queries\":[\"q1\",\"q2\",\"q3\",\"q4\"],\"hypothetical_answer\":\"Hyde answer.\"}"}],"stop_reason":"end_turn"}`)
	}))
	defer srv.Close()
	c := llm.New(llm.Options{BaseURL: srv.URL, Model: "mock", MaxRetries: 0})
	planner := makeLLMQueryPlanner(c)
	qs := planner(context.Background(), "What did Melanie see camping?")
	if len(qs) != 4 {
		t.Fatalf("want 3 queries + hyde = 4, got %v", qs)
	}
	if qs[3] != "Hyde answer." {
		t.Fatalf("unexpected hyde: %v", qs)
	}
}

func TestMakeLLMQueryPlannerNilClient(t *testing.T) {
	if p := makeLLMQueryPlanner(nil); p != nil {
		t.Fatal("nil client should give nil planner")
	}
}
