// Package locomocore adapts the LoCoMo memory benchmark to the refactored
// Core retrieval pipeline: it seeds LoCoMo dialogue turns into Core Storage
// and measures whether each question's gold evidence turns (dia_ids) land in
// the Core retrieval TopK.
//
// This complements the legacy LoCoMo harness in internal/eval (which targets
// the old app/storage runtime); it does not import that runtime.
package locomocore

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	eval "hippora/internal/eval"
)

// Scope returns the Core Scope used for one LoCoMo conversation (its sample_id).
//
// The legacy harness kept one scope per speaker; Core retrieval takes a set of
// VisibleScopes, so a single project scope per conversation sees every turn of
// both speakers without mixing conversations.
func Scope(sampleID string) domain.Scope {
	return domain.Scope{Type: domain.ScopeProject, ID: sampleID}
}

// MemoryIDForDia derives the Core Memory ID from the seeded memory metadata.
// Core MemoryService generates its own random hex IDs, so the adaptor does not
// control them: evidence matching uses the "dia_id" Metadata recorded by Seed.
func MemoryIDForDia(diaID string) string { return diaID }

// DiaID returns the saved dia_id for a Core Memory, or "" when it is not a
// LoCoMo seeded turn.
func DiaID(m domain.Memory) string { return m.Metadata["dia_id"] }

// Seed writes every turn of one conversation into Core Storage as an active
// Memory in the conversation's Scope. Evidence matching reads the "dia_id"
// Metadata recorded on each seeded Memory (Core generates its own random ID).
//
// Seeding is idempotent: the same (sampleID, diaID) always produces the same
// idempotency key, so re-running a conversation is a no-op.
//
// It returns the number of newly created memories (duplicates not counted).
func Seed(ctx context.Context, memories *coreapp.MemoryService, conv eval.LoCoMoConversation) (int, error) {
	if memories == nil {
		return 0, errors.New("Core Memory Service is required")
	}
	seeds := eval.LoCoMoIngestSeeds(conv)
	scope := Scope(conv.SampleID)
	created := 0
	for _, sm := range seeds {
		dia := fmt.Sprintf("%v", sm.Metadata["dia_id"])
		result, err := memories.Create(ctx, coreapp.CreateMemoryInput{
			Type:       "episodic",
			Content:    sm.Content,
			Scope:      scope,
			Importance: 0.8,
			Confidence: 0.9,
			Tags:       []string{"locomo"},
			Metadata: map[string]string{
				"benchmark":     "locomo",
				"locomo_sample": conv.SampleID,
				"dia_id":        dia,
			},
			SourceRef:      "locomo:" + conv.SampleID + "#" + dia,
			IdempotencyKey: string(sm.ID),
		})
		if err != nil {
			return created, fmt.Errorf("seed LoCoMo memory %s: %w", sm.ID, err)
		}
		if !result.Duplicate {
			created++
		}
	}
	return created, nil
}

// QuestionResult is the retrofitted per-question evidence outcome.
type QuestionResult struct {
	Question     string   `json:"question"`
	Category     int      `json:"category"`
	CategoryName string   `json:"category_name"`
	Evidence     []string `json:"evidence"`
	Retrieved    int      `json:"retrieved_evidence"`
	TopK         int      `json:"top_k"`
	Complete     bool     `json:"complete"`
	Rank         []int    `json:"evidence_ranks,omitempty"` // 1-based rank per evidence id inside TopK, 0 if absent
}

// CategoryStats aggregates evidence recall for one LoCoMo QA category.
type CategoryStats struct {
	Questions     int     `json:"questions"`
	EvidenceTotal int     `json:"evidence_total"`
	EvidenceHit   int     `json:"evidence_hit"`
	Complete      int     `json:"complete_questions"`
	Recall        float64 `json:"recall"`        // hit / total evidence
	CompleteRate  float64 `json:"complete_rate"` // complete questions / questions
}

// Report is the LoCoMo-on-Core evaluation report.
type Report struct {
	Total      int                      `json:"total_questions"`
	TopK       int                      `json:"top_k"`
	ByCategory map[string]CategoryStats `json:"by_category"`
	Overall    CategoryStats            `json:"overall"`
	Questions  []QuestionResult         `json:"questions,omitempty"`
}

type retrievalSearch interface {
	Search(context.Context, coreapp.RetrievalInput) (coreapp.RetrievalResult, error)
}

// Evaluate runs each LoCoMo QA pair (non-adversarial by default) through Core
// retrieval and measures per-category evidence recall at TopK.
func Evaluate(ctx context.Context, retrieval retrievalSearch, conv eval.LoCoMoConversation, topK int) (Report, error) {
	return EvaluateWithOptions(ctx, retrieval, conv, ContextOptions{TopK: topK})
}

// EvaluateWithOptions is Evaluate with explicit context options (multi-query).
func EvaluateWithOptions(ctx context.Context, retrieval retrievalSearch, conv eval.LoCoMoConversation, opts ContextOptions) (Report, error) {
	topK := opts.TopK
	if topK <= 0 {
		topK = 10
	}
	if retrieval == nil {
		return Report{}, errors.New("Core Retrieval Service is required")
	}
	scope := Scope(conv.SampleID)
	report := Report{TopK: topK, ByCategory: map[string]CategoryStats{}}
	for _, q := range conv.QA {
		if q.Category == eval.LoCoMoCatAdversarial {
			continue // ambiguous/misleading premises: no gold answer
		}
		if len(q.Evidence) == 0 {
			continue
		}
		queries := []string{q.Question}
		if opts.MultiQuery {
			queries = append(queries, eval.MultiHopQueryVariants(q.Question)...)
		}
		items := mergeRetrievalItems(ctx, retrieval, scope, queries, topK)
		ranks := make(map[string]int, topK)
		for i, item := range items {
			if dia := DiaID(item.Memory); dia != "" {
				ranks[dia] = i + 1
			}
		}
		qr := QuestionResult{
			Question:     q.Question,
			Category:     q.Category,
			CategoryName: eval.LoCoMoCategoryName(q.Category),
			Evidence:     append([]string(nil), q.Evidence...),
			TopK:         topK,
		}
		complete := true
		hit := 0
		for _, dia := range q.Evidence {
			rank := ranks[dia]
			qr.Rank = append(qr.Rank, rank)
			if rank > 0 {
				hit++
			} else {
				complete = false
			}
		}
		qr.Complete = complete
		qr.Retrieved = hit
		report.Total++
		report.Questions = append(report.Questions, qr)

		name := eval.LoCoMoCategoryName(q.Category)
		st := report.ByCategory[name]
		st.Questions++
		st.EvidenceTotal += len(q.Evidence)
		st.EvidenceHit += hit
		if complete {
			st.Complete++
		}
		report.ByCategory[name] = st

		report.Overall.Questions++
		report.Overall.EvidenceTotal += len(q.Evidence)
		report.Overall.EvidenceHit += hit
		if complete {
			report.Overall.Complete++
		}
	}
	for name, st := range report.ByCategory {
		if st.EvidenceTotal > 0 {
			st.Recall = float64(st.EvidenceHit) / float64(st.EvidenceTotal)
		}
		if st.Questions > 0 {
			st.CompleteRate = float64(st.Complete) / float64(st.Questions)
		}
		report.ByCategory[name] = st
	}
	if report.Overall.EvidenceTotal > 0 {
		report.Overall.Recall = float64(report.Overall.EvidenceHit) / float64(report.Overall.EvidenceTotal)
	}
	if report.Overall.Questions > 0 {
		report.Overall.CompleteRate = float64(report.Overall.Complete) / float64(report.Overall.Questions)
	}
	return report, nil
}

// SortedCategoryNames lists the category names in stable order for output.
func (r Report) SortedCategoryNames() []string {
	names := make([]string, 0, len(r.ByCategory))
	for n := range r.ByCategory {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.Compare(names[i], names[j]) < 0
	})
	return names
}
