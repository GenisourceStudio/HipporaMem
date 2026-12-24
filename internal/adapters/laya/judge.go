// Package laya implements a Jev-style System One judge backed by a local Laya
// server (github.com/NandhaKishorM/laya) exposing the /v1/systemone API.
//
// Laya returns calibrated probabilities for typed questions (noul/choice/score).
// For evidence screening we ask one `noul` (yes/no) question per candidate:
// "Does the record contain the information needed to answer the question?"
// We put the question in the state because Laya's multilingual encoder judged
// markedly better that way (0.12 vs 0.03 P(yes) for a relevant record).
package laya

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

// Options configures the Laya judge client.
type Options struct {
	// BaseURL is the Laya server root, e.g. http://127.0.0.1:8010.
	BaseURL string
	// Model names the checkpoint in the request (default "multilingual").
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
		return nil, fmt.Errorf("laya base URL is required")
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = "multilingual"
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
	Type string  `json:"type"`
	Noul float64 `json:"noul"`
}

type systemOneResponse struct {
	Answers map[string]systemOneAnswer `json:"answers"`
	Error   string                     `json:"error"`
}

// JudgeCriterion is the yes/no proposition sent to Laya.
const JudgeCriterion = "Does this record contain the information needed to answer the question?"

// judgeOne asks Laya one `noul` question about one record and returns P(yes).
func (j *Judge) judgeOne(ctx context.Context, question, record string) (float64, error) {
	state := fmt.Sprintf("Question: %s\nRecord: %s", question, record)
	req := systemOneRequest{
		State: state,
		Model: j.model,
		Questions: map[string]noulQuestion{
			"relevant": {Type: "noul", Instructions: JudgeCriterion},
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
		return 0, fmt.Errorf("laya systemone request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("laya status %d", resp.StatusCode)
	}
	var parsed systemOneResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return 0, fmt.Errorf("decode laya response: %w", err)
	}
	if parsed.Error != "" {
		return 0, fmt.Errorf("laya error: %s", parsed.Error)
	}
	ans, ok := parsed.Answers["relevant"]
	if !ok {
		return 0, fmt.Errorf("laya answer missing")
	}
	return ans.Noul, nil
}

// Rerank screens each candidate with Laya and returns IDs ordered by P(yes)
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
