// Package memoryquality keeps offline evaluation harnesses. This file adds the
// MEM-003 labeled dedup/false-merge evaluation on top of memoryintel's scoring.
package memoryquality

import (
	"hippora/internal/core/domain"
	"hippora/internal/memoryintel"
)

// DedupLabel is one human-labeled Memory pair. Want is the ground truth
// verdict; "distinct" labels are the false-merge traps that matter most.
type DedupLabel struct {
	ID   string                   `json:"id"`
	A, B domain.Memory            `json:"-"`
	Want memoryintel.DedupVerdict `json:"want"`
}

// DedupMetrics reports duplicate accuracy and, separately, the false-merge
// rate. NeedsReview outcomes are fail-safe: they are never counted as merges.
type DedupMetrics struct {
	Cases               int     `json:"cases"`
	TrueDuplicates      int     `json:"true_duplicates"`
	PredictedDuplicates int     `json:"predicted_duplicates"`
	CorrectDuplicates   int     `json:"correct_duplicates"`
	FalseMerges         int     `json:"false_merges"`
	MissedDuplicates    int     `json:"missed_duplicates"`
	NeedsReview         int     `json:"needs_review"`
	Precision           float64 `json:"precision"`
	Recall              float64 `json:"recall"`
	F1                  float64 `json:"f1"`
	FalseMergeRate      float64 `json:"false_merge_rate"`
}

// EvaluateDedupDataset scores a labeled set deterministically. A missing Want
// verdict is treated as a distinct label so an unlabeled trap can never be
// silently counted as a successful merge.
func EvaluateDedupDataset(labels []DedupLabel) DedupMetrics {
	m := DedupMetrics{Cases: len(labels)}
	distinctLabels := 0
	for _, label := range labels {
		want := label.Want
		if want == memoryintel.DedupDuplicate {
			m.TrueDuplicates++
		} else {
			distinctLabels++
		}
		got := memoryintel.EvaluateDedup(label.A, label.B).Verdict
		if got == memoryintel.DedupNeedsReview {
			m.NeedsReview++
		}
		predictedDuplicate := got == memoryintel.DedupDuplicate
		if predictedDuplicate {
			m.PredictedDuplicates++
		}
		switch {
		case want == memoryintel.DedupDuplicate && predictedDuplicate:
			m.CorrectDuplicates++
		case want == memoryintel.DedupDuplicate:
			m.MissedDuplicates++
		case predictedDuplicate:
			m.FalseMerges++
		}
	}
	if m.PredictedDuplicates > 0 {
		m.Precision = float64(m.CorrectDuplicates) / float64(m.PredictedDuplicates)
	}
	if m.TrueDuplicates > 0 {
		m.Recall = float64(m.CorrectDuplicates) / float64(m.TrueDuplicates)
	}
	if m.Precision+m.Recall > 0 {
		m.F1 = 2 * m.Precision * m.Recall / (m.Precision + m.Recall)
	}
	if distinctLabels > 0 {
		m.FalseMergeRate = float64(m.FalseMerges) / float64(distinctLabels)
	}
	return m
}
