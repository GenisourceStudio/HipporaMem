package llmcore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hippora/internal/adapters/llm"
	"hippora/internal/core/domain"
)

func TestPropositionJudgeRanksByPYes(t *testing.T) {
	// Mock gateway: p_yes derived from whether content contains "GOLD".
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		p := 0.1
		if len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "GOLD") {
			p = 0.9
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"content":[{"type":"text","text":"{\"p_yes\":%.2f}"}],"stop_reason":"end_turn"}`, p)
	}))
	defer srv.Close()

	client := llm.New(llm.Options{BaseURL: srv.URL, Model: "mock", MaxRetries: 0})
	j, err := NewPropositionJudge(GatewayCompleter{Client: client}, DefaultPropositionJudgeConfig())
	if err != nil {
		t.Fatal(err)
	}
	cands := []domain.Memory{
		{ID: "a", Content: "irrelevant turn"},
		{ID: "b", Content: "GOLD evidence here"},
		{ID: "c", Content: "another irrelevant turn"},
	}
	ids, err := j.Rerank(context.Background(), "question?", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 {
		t.Fatalf("want 3 ids, got %d", len(ids))
	}
	if ids[0] != "b" {
		t.Fatalf("want GOLD first, got %s", ids[0])
	}
}
