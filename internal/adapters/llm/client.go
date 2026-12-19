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
	// Truncated is true when the provider reports a non-completed stop reason.
	// A truncated response is never a complete structured result.
	Truncated  bool
	StopReason string
}

// messageRequest mirrors the Anthropic Messages request body.
type messageRequest struct {
	Model       string        `json:"model"`
	MaxTokens   int           `json:"max_tokens"`
	Temperature *float64      `json:"temperature,omitempty"`
	Thinking    *thinkingConf `json:"thinking,omitempty"`
	System      string        `json:"system,omitempty"`
	Messages    []Message     `json:"messages"`
}

// thinkingConf controls the reasoning block. Reasoning models can spend the
// entire max_tokens budget on "thinking" and return an empty text block (the
// gateway then 502s with "an empty reply"); callers doing extraction or
// evaluation set type=disabled to get a direct answer.
type thinkingConf struct {
	Type string `json:"type"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type messageResponse struct {
	Content    []contentBlock `json:"content"`
	Model      string         `json:"model"`
	StopReason *string        `json:"stop_reason"`
	Usage      struct {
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
	return c.CompleteWithTemperature(ctx, system, msgs, maxTokens, nil)
}

// CompleteNoThinking is Complete with the model's reasoning block disabled.
// Reasoning models can otherwise burn the whole token budget on "thinking" and
// return an empty text block, which surfaces as a gateway error. Use this for
// latency-insensitive-but-critical short answers (QA generation, judging).
func (c *Client) CompleteNoThinking(ctx context.Context, system string, msgs []Message, maxTokens int) (*Result, error) {
	return c.complete(ctx, system, msgs, maxTokens, nil, &thinkingConf{Type: "disabled"})
}

// CompleteWithTemperature is Complete with an explicit temperature. A nil
// temperature omits the field so the provider default applies; pass 0 for
// deterministic output (used by LLM-as-a-Judge, docs 18 §5.4).
func (c *Client) CompleteWithTemperature(ctx context.Context, system string, msgs []Message, maxTokens int, temperature *float64) (*Result, error) {
	return c.complete(ctx, system, msgs, maxTokens, temperature, nil)
}

func (c *Client) complete(ctx context.Context, system string, msgs []Message, maxTokens int, temperature *float64, thinking *thinkingConf) (*Result, error) {
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	req := messageRequest{
		Model:       c.model,
		MaxTokens:   maxTokens,
		Temperature: temperature,
		Thinking:    thinking,
		System:      system,
		Messages:    msgs,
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

	const maxResponseBytes = 8 << 20
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(respBody) > maxResponseBytes {
		return nil, fmt.Errorf("gateway response exceeds %d bytes", maxResponseBytes)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway status %d: %s", resp.StatusCode, truncate(string(respBody), 500))
	}

	var parsed messageResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	var responseFields map[string]json.RawMessage
	if err := json.Unmarshal(respBody, &responseFields); err != nil || responseFields == nil {
		return nil, fmt.Errorf("decode response: expected JSON object")
	}
	// Some gateways omit stop_reason. If it is present, it must be a string;
	// only an explicit end_turn or stop_turn response is completed.
	stopReason, hasStopReason := responseFields["stop_reason"]
	completed := false
	reason := ""
	if hasStopReason && string(stopReason) != "null" {
		if err := json.Unmarshal(stopReason, &reason); err != nil || reason == "" {
			return nil, fmt.Errorf("gateway returned invalid stop_reason")
		}
		completed = reason == "end_turn" || reason == "stop_turn"
	}
	if parsed.Usage.InputTokens < 0 || parsed.Usage.OutputTokens < 0 {
		return nil, fmt.Errorf("gateway returned negative token usage")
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
		StopReason:   reason,
		Truncated:    !completed,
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
