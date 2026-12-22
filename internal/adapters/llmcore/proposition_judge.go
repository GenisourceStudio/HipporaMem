// Package llmcore: PropositionJudge implements a Jev-style System 1 decision
// model with an open-source LLM. It screens each candidate record against a
// typed yes/no proposition and returns P(yes), then ranks by that probability.
//
// Design follows the Mnemon paper (arXiv 2609.36059):
//   - Judgments are typed yes/no propositions with an explicit criterion,
//     each about one record, independent of other judgments (a "wave").
//   - Rules use judgments only through their order and the 1/2 decision,
//     so calibration is not required (calibration invariance).
//   - Counting/arithmetic/multi-hop stays with the answering model (System 2).
//
// It implements ports.MemoryReranker, so it can be installed anywhere a
// reranker is accepted (Core HTTP, eval, etc.).
package llmcore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"hippora/internal/adapters/llm"
	"hippora/internal/core/domain"
)

// PropositionJudgeConfig configures the Jev-style judge.
type PropositionJudgeConfig struct {
	// Criterion is the typed proposition put to the model. The default asks
	// whether the record contains information needed to answer the question.
	Criterion string
	// Workers bounds concurrent judgments within one wave.
	Workers int
	// MaxTokens per judgment response (small: one JSON object).
	MaxTokens int
	// DropBelow: records with P(yes) < DropBelow are excluded (0 = keep all).
	DropBelow float64
}

func DefaultPropositionJudgeConfig() PropositionJudgeConfig {
	return PropositionJudgeConfig{
		Criterion: "Does this record contain information needed to answer the question? Judge only whether the record is relevant evidence; do not count, compute, or reason across records.",
		Workers:   8, MaxTokens: 64, DropBelow: 0,
	}
}

type PropositionJudge struct {
	client *llm.Client
	cfg    PropositionJudgeConfig
}

func NewPropositionJudge(client *llm.Client, cfg PropositionJudgeConfig) (*PropositionJudge, error) {
	if client == nil {
		return nil, fmt.Errorf("proposition judge requires an LLM client")
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 64
	}
	if cfg.Criterion == "" {
		cfg.Criterion = DefaultPropositionJudgeConfig().Criterion
	}
	return &PropositionJudge{client: client, cfg: cfg}, nil
}

const judgeSystem = `You are a fast evidence screener. For each record, answer ONE yes/no proposition with a probability.
Return ONLY a JSON object: {"p_yes": <number 0..1>}. No prose, no fences.
p_yes close to 1 means the record clearly helps answer the question; close to 0 means it does not.
Judge relevance only. Do not count, do arithmetic, compare dates across records, or do multi-hop reasoning.`

type judgment struct {
	index int
	id    domain.MemoryID
	pYes  float64
	err   error
}

// Rerank screens each candidate with the proposition and returns IDs ordered
// by P(yes) descending. Records below DropBelow are excluded when configured.
func (j *PropositionJudge) Rerank(ctx context.Context, query string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	if len(candidates) == 0 {
		return []domain.MemoryID{}, nil
	}
	judgments := make([]judgment, len(candidates))
	sem := make(chan struct{}, j.cfg.Workers)
	var wg sync.WaitGroup
	for i, m := range candidates {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, m domain.Memory) {
			defer wg.Done()
			defer func() { <-sem }()
			p, err := j.judgeOne(ctx, query, m.Content)
			judgments[i] = judgment{index: i, id: m.ID, pYes: p, err: err}
		}(i, m)
	}
	wg.Wait()

	// On judgment error, fall back to the original order for that item (p=0.5)
	// so the judge degrades gracefully instead of dropping evidence.
	for i := range judgments {
		if judgments[i].err != nil {
			judgments[i].pYes = 0.5
		}
	}
	sort.SliceStable(judgments, func(a, b int) bool {
		return judgments[a].pYes > judgments[b].pYes
	})
	out := make([]domain.MemoryID, 0, len(judgments))
	for _, jd := range judgments {
		if j.cfg.DropBelow > 0 && jd.pYes < j.cfg.DropBelow {
			continue
		}
		out = append(out, jd.id)
	}
	return out, nil
}

func (j *PropositionJudge) judgeOne(ctx context.Context, query, content string) (float64, error) {
	prompt := fmt.Sprintf("Question:\n%s\n\nProposition: %s\n\nRecord:\n%s\n\nReturn {\"p_yes\": 0..1}.", query, j.cfg.Criterion, content)
	res, err := j.client.CompleteNoThinking(ctx, judgeSystem, []llm.Message{{Role: "user", Content: prompt}}, j.cfg.MaxTokens)
	if err != nil {
		return 0, err
	}
	if res == nil {
		return 0, fmt.Errorf("empty judge response")
	}
	text := strings.TrimSpace(res.Text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	var parsed struct {
		PYes *float64 `json:"p_yes"`
	}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil || parsed.PYes == nil {
		return 0, fmt.Errorf("parse judge response: %q", text)
	}
	if *parsed.PYes < 0 {
		return 0, nil
	}
	if *parsed.PYes > 1 {
		return 1, nil
	}
	return *parsed.PYes, nil
}
