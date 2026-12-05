// Package llm implements the Model Adapter against the Flowrig gateway using
// the Anthropic Messages protocol (/v1/messages). The Cognitive Core depends on
// a narrow Model interface (defined in internal/app), never on this concrete
// client, so the provider can be swapped (docs 05 §14, docs 10 §8).
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a minimal Anthropic-protocol client for the Flowrig gateway.
type Client struct {
	baseURL    string
	token      string
	model      string
	http       *http.Client
	timeout    time.Duration
	maxRetries int
}

// Options configures a Client.
type Options struct {
	BaseURL    string
	Token      string
	Model      string
	Timeout    time.Duration
	MaxRetries int
}

// New builds a Client.
func New(opts Options) *Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxRetries := opts.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	return &Client{
		baseURL:    strings.TrimRight(opts.BaseURL, "/"),
		token:      opts.Token,
		model:      opts.Model,
		http:       &http.Client{Timeout: timeout},
		timeout:    timeout,
		maxRetries: maxRetries,
	}
}

// Message is a single message in the Anthropic protocol.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Result is the parsed text + usage from a completion.
type Result struct {
	Text         string
	InputTokens  int
	OutputTokens int
	Model        string
}

// messageRequest mirrors the Anthropic Messages request body.
type messageRequest struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    string    `json:"system,omitempty"`
	Messages  []Message `json:"messages"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type messageResponse struct {
	Content []contentBlock `json:"content"`
	Model   string         `json:"model"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// Complete sends a single-turn request and returns the assistant text plus
// token usage. It extracts only the "text" content blocks, skipping any
// "thinking" blocks the model may emit.
func (c *Client) Complete(ctx context.Context, system string, msgs []Message, maxTokens int) (*Result, error) {
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	req := messageRequest{
		Model:     c.model,
		MaxTokens: maxTokens,
		System:    system,
		Messages:  msgs,
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		res, err := c.do(ctx, req)
		if err == nil {
			return res, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func (c *Client) do(ctx context.Context, req messageRequest) (*Result, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.token)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway status %d: %s", resp.StatusCode, truncate(string(respBody), 500))
	}

	var parsed messageResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("gateway error %s: %s", parsed.Error.Type, parsed.Error.Message)
	}

	var sb strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}

	return &Result{
		Text:         sb.String(),
		InputTokens:  parsed.Usage.InputTokens,
		OutputTokens: parsed.Usage.OutputTokens,
		Model:        parsed.Model,
	}, nil
}

func backoff(attempt int) time.Duration {
	// Exponential backoff: 1s, 2s, 4s, ... capped at 10s.
	d := time.Duration(1<<uint(attempt-1)) * time.Second
	if d > 10*time.Second {
		d = 10 * time.Second
	}
	return d
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
