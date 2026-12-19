// Package crossencoder provides a Core ports.MemoryReranker client backed by a
// local HTTP cross-encoder scoring service (e.g. bge-reranker-v2-m3 served by
// scripts/reranker_service.py).
//
// It reorders an already-authorized candidate set only: the Core re-validates
// the returned order (every supplied ID exactly once, no synthesized IDs).
package crossencoder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// Options configures the reranker client.
type Options struct {
	BaseURL string        // e.g. http://127.0.0.1:8765
	Timeout time.Duration // zero uses default 60s
}

// Reranker calls the local cross-encoder service at POST /rerank.
type Reranker struct {
	baseURL string
	client  *http.Client
}

type rerankRequest struct {
	Query      string   `json:"query"`
	Candidates []string `json:"candidates"`
}

type rerankResponse struct {
	Scores []float64 `json:"scores"`
}

// New builds a cross-encoder reranker client.
func New(opts Options) (*Reranker, error) {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		return nil, errors.New("cross-encoder service base URL is required")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Reranker{baseURL: strings.TrimRight(base, "/"), client: &http.Client{Timeout: timeout}}, nil
}

// Rerank scores each candidate with the cross-encoder and returns IDs sorted
// by descending score (stable on ties by input order).
func (r *Reranker) Rerank(ctx context.Context, query string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	if r == nil || r.client == nil {
		return nil, errors.New("cross-encoder reranker is not configured")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return []domain.MemoryID{}, nil
	}
	texts := make([]string, len(candidates))
	for i, m := range candidates {
		texts[i] = m.Content
	}
	body, err := json.Marshal(rerankRequest{Query: query, Candidates: texts})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/rerank", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cross-encoder rerank request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cross-encoder service status %d", resp.StatusCode)
	}
	var parsed rerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode cross-encoder response: %w", err)
	}
	if len(parsed.Scores) != len(candidates) {
		return nil, fmt.Errorf("cross-encoder returned %d scores for %d candidates", len(parsed.Scores), len(candidates))
	}
	order := make([]int, len(candidates))
	for i := range order {
		order[i] = i
	}
	// stable descending sort by score
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && parsed.Scores[order[j]] > parsed.Scores[order[j-1]]; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	out := make([]domain.MemoryID, len(candidates))
	for i, idx := range order {
		out[i] = candidates[idx].ID
	}
	return out, nil
}

var _ ports.MemoryReranker = (*Reranker)(nil)
