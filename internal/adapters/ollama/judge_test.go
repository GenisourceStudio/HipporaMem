package ollama

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestJudgeClientComplete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"response":"{\"p_yes\":0.85}"}`)
	}))
	defer srv.Close()
	c, err := NewJudgeClient(srv.URL, "mock-model", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	text, err := c.Complete(context.Background(), "system", "user", 64)
	if err != nil {
		t.Fatal(err)
	}
	if text != `{"p_yes":0.85}` {
		t.Fatalf("unexpected text %q", text)
	}
}
