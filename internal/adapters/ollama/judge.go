// Package ollama: JudgeClient implements a minimal text-generation client for
// Jev-style proposition judging via the local Ollama /api/generate endpoint.
// It is intentionally small: one prompt in, one text out, no thinking/tooling.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// JudgeClient calls Ollama's generate endpoint for short boolean judgments.
type JudgeClient struct {
	baseURL string
	model   string
	client  *http.Client
	// BoolMode asks for plain YES/NO instead of JSON p_yes. Small local models
	// handle a single token far better than JSON probabilities.
	BoolMode bool
}

// NewJudgeClient builds a local Ollama judge client.
func NewJudgeClient(baseURL, model string, timeout time.Duration) (*JudgeClient, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, fmt.Errorf("ollama judge requires a model")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &JudgeClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		client:  &http.Client{Timeout: timeout},
	}, nil
}

type generateRequest struct {
	Model   string `json:"model"`
	Prompt  string `json:"prompt"`
	System  string `json:"system"`
	Stream  bool   `json:"stream"`
	Think   bool   `json:"think"`
	Format  string `json:"format"`
	Options struct {
		Temperature float64 `json:"temperature"`
		NumPredict  int     `json:"num_predict"`
	} `json:"options"`
}

type generateResponse struct {
	Response string `json:"response"`
	Error    string `json:"error"`
}

// Complete sends a system+user prompt and returns the generated text.
func (j *JudgeClient) Complete(ctx context.Context, system, user string, maxTokens int) (string, error) {
	format := "json"
	if j.BoolMode {
		format = ""
	}
	req := generateRequest{Model: j.model, Prompt: user, System: system, Stream: false, Think: false, Format: format}
	req.Options.Temperature = 0
	req.Options.NumPredict = maxTokens
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, j.baseURL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := j.client.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("ollama judge request: %w", err)
	}
	defer resp.Body.Close()
	var parsed generateResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("decode ollama judge: %w", err)
	}
	if parsed.Error != "" {
		return "", fmt.Errorf("ollama judge: %s", parsed.Error)
	}
	text := strings.TrimSpace(parsed.Response)
	if j.BoolMode {
		upper := strings.ToUpper(text)
		if strings.HasPrefix(upper, "YES") {
			return "1", nil
		}
		if strings.HasPrefix(upper, "NO") {
			return "0", nil
		}
	}
	return text, nil
}
