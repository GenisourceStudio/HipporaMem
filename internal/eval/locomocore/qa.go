package locomocore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	eval "hippora/internal/eval"
)

// The prompts mirror the legacy LoCoMo QA prompts (internal/app/model.go).
// They are duplicated rather than imported because the legacy package pulls in
// the old app/storage runtime that this Core adaptor must not depend on.
const answerSystemPrompt = `You answer a question about a conversation using ONLY the retrieved context provided below. Do not use outside knowledge beyond what the context supports. Answer concisely and directly. If the context is insufficient, say so.`

const judgeSystemPrompt = `You judge whether a predicted answer to a question is correct, given a reference (ground-truth) answer.

Output ONLY a JSON object with a single boolean field "correct". No prose, no fences.

"correct" is true when the predicted answer conveys the same fact as the reference answer. Judge meaning, not wording:
- Minor phrasing, synonym, or formatting differences are fine (e.g. "7 May 2023" vs "May 7, 2023").
- A relative time expression that resolves to the reference date is correct when the question supplies the anchor date.
- If the predicted answer is vaguer than the reference but still points to the same fact, count it correct.

"correct" is false when the predicted answer is wrong, misses the key fact, contradicts the reference, or says it does not know.

Example: {"correct":true}`

// QACompleter is the narrow model port needed for LoCoMo QA accuracy. It is
// satisfied by *llm.Client via a tiny wrapper (see NewLLMQAFunctions).
type QACompleter interface {
	Answer(ctx context.Context, question string, contexts []string) (string, error)
	Judge(ctx context.Context, question, reference, predicted string) (bool, error)
}

// LLMQA implements QACompleter on top of an llm client function pair. It
// avoids importing the legacy app.Model interface.
type LLMQA struct {
	Complete func(ctx context.Context, system string, prompt string, maxTokens int) (string, error)
}

func (q LLMQA) Answer(ctx context.Context, question string, contexts []string) (string, error) {
	var sb strings.Builder
	sb.WriteString("Context:\n")
	for i, c := range contexts {
		fmt.Fprintf(&sb, "[%d] %s\n", i+1, c)
	}
	sb.WriteString("\nQuestion: ")
	sb.WriteString(question)
	out, err := q.Complete(ctx, answerSystemPrompt, sb.String(), 16384)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (q LLMQA) Judge(ctx context.Context, question, reference, predicted string) (bool, error) {
	prompt := fmt.Sprintf("Question:\n%s\n\nReference answer:\n%s\n\nPredicted answer:\n%s", question, reference, predicted)
	out, err := q.Complete(ctx, judgeSystemPrompt, prompt, 8192)
	if err != nil {
		return false, err
	}
	cleaned := stripCodeFences(out)
	var result struct {
		Correct bool `json:"correct"`
	}
	if err := json.Unmarshal([]byte(cleaned), &result); err != nil {
		return false, fmt.Errorf("parse judge JSON: %w (raw=%q)", err, truncateString(out, 200))
	}
	return result.Correct, nil
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		if j := strings.LastIndex(s, "```"); j >= 0 {
			s = s[:j]
		}
		return strings.TrimSpace(s)
	}
	return s
}

func truncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// QAResult is the per-question QA accuracy outcome.
type QAResult struct {
	Question  string `json:"question"`
	Reference string `json:"reference"`
	Predicted string `json:"predicted"`
	Category  int    `json:"category"`
	Correct   bool   `json:"correct"`
}

// QAReport aggregates LoCoMo QA accuracy by category.
type QAReport struct {
	Total      int                `json:"total"`
	Correct    int                `json:"correct"`
	Accuracy   float64            `json:"accuracy"`
	ByCategory map[string]QATally `json:"by_category"`
	Questions  []QAResult         `json:"questions,omitempty"`
}

type QATally struct {
	Questions int     `json:"questions"`
	Correct   int     `json:"correct"`
	Accuracy  float64 `json:"accuracy"`
}

// EvaluateQA answers each non-adversarial LoCoMo question from the Core
// retrieval context (TopK) and asks the judge whether it matches the reference.
// It is the QA accuracy counterpart of Evaluate (evidence recall); it needs an
// LLM (the ctx-faithful "answer only from context" prompt).
// ContextOptions governs how much retrieval context is given to the answerer.
type ContextOptions struct {
	TopK int
	// MultiQuery additionally retrieves rule-based (subject, predicate) query
	// variants and merges the candidate pool (docs 18 §10.9). It is a cheap,
	// deterministic ablation that targets multi-hop aggregation questions.
	MultiQuery bool
	// QueryPlanner optionally returns extra search queries for a question
	// (e.g. LLM-planned paraphrases plus a HyDE hypothetical answer). The
	// returned queries are merged with the original question. nil = disabled.
	QueryPlanner func(ctx context.Context, question string) []string
}

func EvaluateQA(ctx context.Context, retrieval retrievalSearch, qa QACompleter, conv eval.LoCoMoConversation, topK int) (QAReport, error) {
	return EvaluateQAWithOptions(ctx, retrieval, qa, conv, ContextOptions{TopK: topK})
}

// EvaluateQAWithOptions is EvaluateQA with explicit context options.
func EvaluateQAWithOptions(ctx context.Context, retrieval retrievalSearch, qa QACompleter, conv eval.LoCoMoConversation, opts ContextOptions) (QAReport, error) {
	if retrieval == nil {
		return QAReport{}, errors.New("Core Retrieval Service is required")
	}
	if qa == nil {
		return QAReport{}, errors.New("QA model is required")
	}
	topK := opts.TopK
	if topK <= 0 {
		topK = 10
	}
	scope := Scope(conv.SampleID)
	report := QAReport{ByCategory: map[string]QATally{}}
	for _, q := range conv.QA {
		if q.Category == eval.LoCoMoCatAdversarial {
			continue
		}
		if strings.TrimSpace(q.Answer) == "" {
			continue
		}
		queries := []string{q.Question}
		if opts.MultiQuery {
			queries = append(queries, eval.MultiHopQueryVariants(q.Question)...)
		}
		if opts.QueryPlanner != nil {
			for _, extra := range opts.QueryPlanner(ctx, q.Question) {
				if s := strings.TrimSpace(extra); s != "" {
					queries = append(queries, s)
				}
			}
		}
		items := mergeRetrievalItems(ctx, retrieval, scope, queries, topK)
		contexts := make([]string, 0, len(items))
		for _, item := range items {
			// Annotate each context with its session date so the answerer can
			// resolve relative time expressions ("yesterday") against real dates
			// (same convention as the legacy LoCoMo runner).
			if dia := DiaID(item.Memory); dia != "" {
				if date := conv.SessionDate(dia); date != "" {
					contexts = append(contexts, fmt.Sprintf("[%s] %s", date, item.Memory.Content))
					continue
				}
			}
			contexts = append(contexts, item.Memory.Content)
		}
		// Both answerer and judge get the conversation timeline for relative dates.
		question := q.Question
		if dr := conv.DateRange(); dr != "" {
			question = fmt.Sprintf("%s\n(Conversation timeline: %s)", q.Question, dr)
		}
		predicted, err := qa.Answer(ctx, question, contexts)
		if err != nil {
			return QAReport{}, fmt.Errorf("answer %q: %w", q.Question, err)
		}
		correct, err := qa.Judge(ctx, question, q.Answer, predicted)
		if err != nil {
			return QAReport{}, fmt.Errorf("judge %q: %w", q.Question, err)
		}
		report.Questions = append(report.Questions, QAResult{
			Question: q.Question, Reference: q.Answer, Predicted: predicted,
			Category: q.Category, Correct: correct,
		})
		report.Total++
		if correct {
			report.Correct++
		}
		name := eval.LoCoMoCategoryName(q.Category)
		t := report.ByCategory[name]
		t.Questions++
		if correct {
			t.Correct++
		}
		report.ByCategory[name] = t
	}
	if report.Total > 0 {
		report.Accuracy = float64(report.Correct) / float64(report.Total)
	}
	for name, t := range report.ByCategory {
		if t.Questions > 0 {
			t.Accuracy = float64(t.Correct) / float64(t.Questions)
		}
		report.ByCategory[name] = t
	}
	return report, nil
}

// mergeRetrievalItems runs each query through Core retrieval and merges the
// candidate pools by Memory ID (first query first, deduplicated), capping at
// TopK. Multi-query variants share a bounded per-query quota.
func mergeRetrievalItems(ctx context.Context, retrieval retrievalSearch, scope domain.Scope, queries []string, topK int) []coreapp.RetrievalItem {
	if len(queries) == 0 || topK <= 0 {
		return nil
	}
	seen := map[domain.MemoryID]bool{}
	out := make([]coreapp.RetrievalItem, 0, topK)
	// The primary query gets most of the budget; each derived variant gets a
	// small dedicated quota so a fully populated primary cannot lock variants out.
	primaryQuota := topK
	variantQuota := 0
	if len(queries) > 1 {
		// Primary query keeps at least half the budget; the remaining slots are
		// shared by all extra queries (rule variants / LLM-planned / HyDE).
		variantQuota = topK / 4
		if len(queries) > 2 {
			variantQuota = topK / 2 / (len(queries) - 1)
		}
		if variantQuota < 1 {
			variantQuota = 1
		}
		primaryQuota = topK - variantQuota*(len(queries)-1)
		if primaryQuota < topK/2 {
			primaryQuota = topK / 2
		}
		if primaryQuota < 1 {
			primaryQuota = 1
		}
	}
	for qi, query := range queries {
		quota := primaryQuota
		if qi > 0 {
			quota = variantQuota
		}
		result, err := retrieval.Search(ctx, coreapp.RetrievalInput{
			Query:          query,
			VisibleScopes:  []domain.Scope{scope},
			TopK:           quota,
			CandidateLimit: quota * 5,
		})
		if err != nil {
			continue
		}
		taken := 0
		for _, item := range result.Items {
			if seen[item.Memory.ID] {
				continue
			}
			if taken >= quota || len(out) >= topK {
				break
			}
			seen[item.Memory.ID] = true
			out = append(out, item)
			taken++
		}
	}
	return out
}
