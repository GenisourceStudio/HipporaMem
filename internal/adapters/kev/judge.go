// Package kev implements a Jev-style System One judge backed by a local Kev
// (github.com/jaredpalmer/kev) server exposing the TypeSafe-compatible
// POST /v1/systemone API.
//
// Kev asks typed questions about a shared `state` and returns calibrated
// probabilities. For evidence screening we send one `noul` (yes/no) question
// per candidate record: "Does this record contain the information needed to
// answer the question?" and rank candidates by P(yes).
package kev

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"hippora/internal/core/domain"
)

// Options configures the Kev judge client.
type Options struct {
	// BaseURL is the Kev server root, e.g. http://127.0.0.1:8009.
	BaseURL string
	// Model is the model name in the request (default "kev-latest").
	Model string
	// APIKey is sent as a bearer token when the server requires one.
	APIKey string
	// Timeout bounds one HTTP request (default 60s).
	Timeout time.Duration
	// Workers bounds concurrent judgments (default 4).
	Workers int
}

type Judge struct {
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
	workers int
}

func New(opts Options) (*Judge, error) {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("kev base URL is required")
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = "kev-latest"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 4
	}
	return &Judge{
		baseURL: strings.TrimRight(base, "/"),
		model:   model,
		apiKey:  strings.TrimSpace(opts.APIKey),
		client:  &http.Client{Timeout: timeout},
		workers: workers,
	}, nil
}

type noulQuestion struct {
	Type         string                 `json:"type"`
	Instructions string                 `json:"instructions"`
	Criteria     map[string]interface{} `json:"criteria,omitempty"`
}

type systemOneRequest struct {
	State     string                  `json:"state"`
	Model     string                  `json:"model"`
	Questions map[string]noulQuestion `json:"questions"`
}

type systemOneAnswer struct {
	Type       string  `json:"type"`
	Noul       float64 `json:"noul"`
	Choice     string  `json:"choice"`
	Confidence float64 `json:"confidence"`
}

type systemOneResponse struct {
	Answers map[string]systemOneAnswer `json:"answers"`
	Error   string                     `json:"error"`
}

// JudgeCriterion is the yes/no proposition sent to Kev.
const JudgeCriterion = "Does this record contain the information needed to answer the question?"

// judgeOne asks Kev one `noul` question about one record and returns P(yes).
func (j *Judge) judgeOne(ctx context.Context, question, record string) (float64, error) {
	req := systemOneRequest{
		State: record,
		Model: j.model,
		Questions: map[string]noulQuestion{
			"relevant": {
				Type:         "noul",
				Instructions: JudgeCriterion,
				Criteria: map[string]interface{}{
					"true":  "The record contains information needed to answer the question",
					"false": "The record does not contain the needed information",
				},
			},
		},
	}
	body, err := json.Marshal(req)
	if err != nil {
		return 0, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, j.baseURL+"/v1/systemone", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if j.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+j.apiKey)
	}
	resp, err := j.client.Do(httpReq)
	if err != nil {
		return 0, fmt.Errorf("kev systemone request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("kev status %d", resp.StatusCode)
	}
	var parsed systemOneResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return 0, fmt.Errorf("decode kev response: %w", err)
	}
	if parsed.Error != "" {
		return 0, fmt.Errorf("kev error: %s", parsed.Error)
	}
	ans, ok := parsed.Answers["relevant"]
	if !ok {
		return 0, fmt.Errorf("kev answer missing")
	}
	return ans.Noul, nil
}

// Rerank screens each candidate with Kev and returns IDs ordered by P(yes)
// descending. On a per-candidate error it falls back to neutral 0.5.
func (j *Judge) Rerank(ctx context.Context, query string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	if len(candidates) == 0 {
		return []domain.MemoryID{}, nil
	}
	probs := make([]float64, len(candidates))
	sem := make(chan struct{}, j.workers)
	var wg sync.WaitGroup
	for i, m := range candidates {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, m domain.Memory) {
			defer wg.Done()
			defer func() { <-sem }()
			p, err := j.judgeOne(ctx, query, m.Content)
			if err != nil {
				p = 0.5
			}
			probs[i] = p
		}(i, m)
	}
	wg.Wait()
	order := make([]int, len(candidates))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return probs[order[a]] > probs[order[b]] })
	out := make([]domain.MemoryID, len(candidates))
	for i, idx := range order {
		out[i] = candidates[idx].ID
	}
	return out, nil
}
