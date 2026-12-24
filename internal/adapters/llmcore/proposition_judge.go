// Package llmcore: PropositionJudge implements a Jev-style System 1 decision
// model. It screens each candidate record against a typed yes/no proposition
// and returns P(yes), then ranks by that probability.
//
// Design follows the Mnemon paper (arXiv 2609.36059):
//   - Typed yes/no propositions with explicit criteria, one record each.
//   - Wave-parallel judgments (worker pool).
//   - Calibration invariance: rules use only order and the 1/2 decision.
//   - Counting/arithmetic/multi-hop stays with System 2 (answering model).
//
// It implements ports.MemoryReranker, so it plugs into the existing
// wide-recall -> rerank -> budget-truncation path.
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

// Completer is the narrow text-completion port the judge needs. Both the
// gateway LLM client and a local Ollama judge client satisfy it.
type Completer interface {
	Complete(ctx context.Context, system, user string, maxTokens int) (string, error)
}

// GatewayCompleter adapts the gateway llm.Client to the Completer port.
type GatewayCompleter struct{ Client *llm.Client }

func (g GatewayCompleter) Complete(ctx context.Context, system, user string, maxTokens int) (string, error) {
	res, err := g.Client.CompleteNoThinking(ctx, system, []llm.Message{{Role: "user", Content: user}}, maxTokens)
	if err != nil {
		return "", err
	}
	if res == nil {
		return "", fmt.Errorf("empty completion")
	}
	return res.Text, nil
}

// PropositionJudgeConfig configures the Jev-style judge.
type PropositionJudgeConfig struct {
	Criterion string
	Workers   int
	MaxTokens int
	DropBelow float64
	// BoolMode uses a plain YES/NO prompt instead of JSON p_yes. Small local
	// models are far more reliable with one token than with JSON probabilities.
	BoolMode bool
}

func DefaultPropositionJudgeConfig() PropositionJudgeConfig {
	return PropositionJudgeConfig{
		Criterion: "Does this record contain information needed to answer the question? Judge only whether the record is relevant evidence; do not count, compute, or reason across records.",
		Workers:   8, MaxTokens: 64, DropBelow: 0,
	}
}

type PropositionJudge struct {
	completer Completer
	cfg       PropositionJudgeConfig
}

func NewPropositionJudge(completer Completer, cfg PropositionJudgeConfig) (*PropositionJudge, error) {
	if completer == nil {
		return nil, fmt.Errorf("proposition judge requires a completer")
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
	return &PropositionJudge{completer: completer, cfg: cfg}, nil
}

const judgeSystem = `You are a fast evidence screener. For each record, answer ONE yes/no proposition with a probability.
Return ONLY a JSON object: {"p_yes": <number 0..1>}. No prose, no fences.
p_yes close to 1 means the record clearly helps answer the question; close to 0 means it does not.
Judge relevance only. Do not count, do arithmetic, compare dates across records, or do multi-hop reasoning.`

type judgment struct {
	id   domain.MemoryID
	pYes float64
	err  error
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
			judgments[i] = judgment{id: m.ID, pYes: p, err: err}
		}(i, m)
	}
	wg.Wait()

	// On judge error, fall back to neutral (p=0.5) so evidence is not dropped.
	for i := range judgments {
		if judgments[i].err != nil {
			judgments[i].pYes = 0.5
		}
	}
	sort.SliceStable(judgments, func(a, b int) bool { return judgments[a].pYes > judgments[b].pYes })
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
	if j.cfg.BoolMode {
		prompt := fmt.Sprintf("Question: %s\nRecord: %s\nDoes the record contain the answer to the question? Answer YES or NO, one word only.", query, content)
		text, err := j.completer.Complete(ctx, "Answer YES if the record contains the answer to the question, NO otherwise. Reply with one word only.", prompt, 4)
		if err != nil {
			return 0, err
		}
		upper := strings.ToUpper(strings.TrimSpace(text))
		if strings.HasPrefix(upper, "YES") {
			return 1, nil
		}
		if strings.HasPrefix(upper, "NO") {
			return 0, nil
		}
		return 0.5, nil
	}
	prompt := fmt.Sprintf("Question:\n%s\n\nProposition: %s\n\nRecord:\n%s\n\nReturn {\"p_yes\": 0..1}.", query, j.cfg.Criterion, content)
	text, err := j.completer.Complete(ctx, judgeSystem, prompt, j.cfg.MaxTokens)
	if err != nil {
		return 0, err
	}
	text = strings.TrimSpace(text)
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
