// Package eval implements the Stage 0 Evaluation Harness: a versioned dataset
// plus repeatable metric computation for retrieval quality (docs 09 §14, §17).
//
// Round 4 implements the retrieval metrics (Precision@K, Recall@K, MRR, nDCG)
// over a small fixed dataset. Formation/dedup/conflict metrics are added in
// later stages.
package eval

import (
	"math"
	"sort"
)

// Query is a single retrieval test case: a query plus the set of memory IDs
// that are considered relevant (ground truth).
type Query struct {
	Query    string
	Relevant []string // ordered by descending relevance for nDCG
}

// Dataset is a versioned collection of retrieval queries.
type Dataset struct {
	Name    string
	Version string
	Queries []Query
}

// RankedResult is one retrieved item with its relevance judgment.
type RankedResult struct {
	MemoryID string
	Relevant bool
}

// Metrics is the aggregated retrieval quality report.
type Metrics struct {
	PrecisionAtK float64
	RecallAtK    float64
	MRR          float64
	NDCG         float64
	Queries      int
}

// ComputeMetrics calculates Precision@K, Recall@K, MRR, and nDCG over a set of
// per-query ranked results.
func ComputeMetrics(results map[string][]RankedResult, k int) Metrics {
	if k <= 0 {
		k = 10
	}

	var m Metrics
	m.Queries = len(results)
	if m.Queries == 0 {
		return m
	}

	var precSum, recallSum, mrrSum, ndcgSum float64
	for _, ranked := range results {
		relevantSet := map[string]bool{}
		var relOrder []string
		for _, r := range ranked {
			if r.Relevant {
				relevantSet[r.MemoryID] = true
				relOrder = append(relOrder, r.MemoryID)
			}
		}
		totalRelevant := len(relevantSet)
		if totalRelevant == 0 {
			continue
		}

		topK := ranked
		if len(topK) > k {
			topK = topK[:k]
		}

		// Precision@K and Recall@K.
		hits := 0
		for _, r := range topK {
			if r.Relevant {
				hits++
			}
		}
		precSum += float64(hits) / float64(len(topK))
		recallSum += float64(hits) / float64(totalRelevant)

		// MRR: reciprocal of the first relevant rank.
		for i, r := range topK {
			if r.Relevant {
				mrrSum += 1.0 / float64(i+1)
				break
			}
		}

		// nDCG@K (binary relevance).
		ndcgSum += binaryNDCG(topK, k)
	}

	n := float64(m.Queries)
	m.PrecisionAtK = precSum / n
	m.RecallAtK = recallSum / n
	m.MRR = mrrSum / n
	m.NDCG = ndcgSum / n
	return m
}

// binaryNDCG computes nDCG@k with binary relevance (relevant=1, else 0).
func binaryNDCG(ranked []RankedResult, k int) float64 {
	if len(ranked) > k {
		ranked = ranked[:k]
	}
	// DCG.
	dcg := 0.0
	for i, r := range ranked {
		rel := 0.0
		if r.Relevant {
			rel = 1.0
		}
		dcg += rel / log2(float64(i)+2)
	}
	// IDCG: ideal ordering (all relevant items first).
	relCount := 0
	for _, r := range ranked {
		if r.Relevant {
			relCount++
		}
	}
	idcg := 0.0
	for i := 0; i < relCount && i < k; i++ {
		idcg += 1.0 / log2(float64(i)+2)
	}
	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}

func log2(x float64) float64 {
	return math.Log2(x)
}

// sortedKeys returns sorted keys of a map (for deterministic iteration).
func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
