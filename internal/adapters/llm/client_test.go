package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCompleteParsesTextBlocks(t *testing.T) {
	// A fake gateway that returns a message with thinking + text blocks.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		resp := messageResponse{
			Content: []contentBlock{
				{Type: "thinking", Text: "internal reasoning"},
				{Type: "text", Text: "你好"},
			},
			Model: "group/test",
		}
		resp.Usage.InputTokens = 10
		resp.Usage.OutputTokens = 5
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, Token: "t", Model: "m", Timeout: time.Second})
	res, err := c.Complete(context.Background(), "sys", []Message{{Role: "user", Content: "hi"}}, 100)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Text != "你好" {
		t.Errorf("text = %q, want 你好 (thinking block must be skipped)", res.Text)
	}
	if res.InputTokens != 10 || res.OutputTokens != 5 {
		t.Errorf("usage = %+v", res)
	}
}

func TestCompleteHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"type":"server_error","message":"boom"}}`))
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, Token: "t", Model: "m", Timeout: time.Second, MaxRetries: 0})
	_, err := c.Complete(context.Background(), "", []Message{{Role: "user", Content: "hi"}}, 100)
	if err == nil {
		t.Fatal("expected error for HTTP 500")
	}
}

func TestCompleteGatewayErrorField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"error":{"type":"api_error","message":"model not found"}}`))
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, Token: "t", Model: "m", Timeout: time.Second})
	_, err := c.Complete(context.Background(), "", []Message{{Role: "user", Content: "hi"}}, 100)
	if err == nil {
		t.Fatal("expected error for gateway error field")
	}
}

func TestBackoff(t *testing.T) {
	cases := map[int]time.Duration{
		1: time.Second,
		2: 2 * time.Second,
		3: 4 * time.Second,
		4: 8 * time.Second,
		6: 10 * time.Second, // capped
	}
	for attempt, want := range cases {
		if got := backoff(attempt); got != want {
			t.Errorf("backoff(%d) = %v, want %v", attempt, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("abcdefghij", 5); got != "abcde..." {
		t.Errorf("truncate = %q", got)
	}
}

func TestCompleteMarksProviderTruncation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reason    map[string]any
		truncated bool
	}{
		{"end-turn", map[string]any{"stop_reason": "end_turn"}, false},
		{"stop-turn", map[string]any{"stop_reason": "stop_turn"}, false},
		{"tool-use", map[string]any{"stop_reason": "tool_use"}, true},
		{"max-tokens", map[string]any{"stop_reason": "max_tokens"}, true},
		{"null", map[string]any{"stop_reason": nil}, true},
		{"missing", map[string]any{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				m := map[string]any{"content": []map[string]string{{"type": "text", "text": "{\"candidates\":[]}"}}, "model": "test", "usage": map[string]int{"input_tokens": 2, "output_tokens": 1}}
				for key, value := range tc.reason {
					m[key] = value
				}
				_ = json.NewEncoder(w).Encode(m)
			}))
			defer srv.Close()
			c := New(Options{BaseURL: srv.URL, Token: "not-a-secret", Model: "m", MaxRetries: 0})
			result, err := c.CompleteNoThinking(context.Background(), "sys", []Message{{Role: "user", Content: "hi"}}, 50)
			if err != nil {
				t.Fatal(err)
			}
			if result.Truncated != tc.truncated {
				t.Fatalf("stop_reason=%v, truncated=%v, want %v", tc.reason, result.Truncated, tc.truncated)
			}
		})
	}
}

func TestCompleteRejectsUnfinishedStopReasonTypeAndOversizedResponse(t *testing.T) {
	for name, body := range map[string]string{
		"object":         `{"stop_reason":{},"content":[]}`,
		"blank":          `{"stop_reason":"","content":[]}`,
		"number":         `{"stop_reason":4,"content":[]}`,
		"negative-usage": `{"usage":{"input_tokens":-1},"content":[]}`,
		"too-large":      `{"content":[{"type":"text","text":"` + strings.Repeat("x", 8<<20) + `"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
			defer srv.Close()
			c := New(Options{BaseURL: srv.URL, Token: "not-a-secret", Model: "m", Timeout: time.Second, MaxRetries: 0})
			if _, err := c.CompleteNoThinking(context.Background(), "sys", nil, 20); err == nil {
				t.Fatalf("invalid response did not fail: %s", name)
			}
		})
	}
}
