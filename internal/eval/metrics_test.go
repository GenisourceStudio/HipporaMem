package eval

import (
	"math"
	"testing"
)

func TestComputeMetricsPerfect(t *testing.T) {
	results := map[string][]RankedResult{
		"q1": {{MemoryID: "a", Relevant: true}, {MemoryID: "b", Relevant: true}},
		"q2": {{MemoryID: "c", Relevant: true}},
	}
	m := ComputeMetrics(results, 10)
	if m.PrecisionAtK != 1.0 || m.RecallAtK != 1.0 || m.MRR != 1.0 || m.NDCG != 1.0 {
		t.Errorf("perfect results should be 1.0, got P=%v R=%v MRR=%v nDCG=%v",
			m.PrecisionAtK, m.RecallAtK, m.MRR, m.NDCG)
	}
}

func TestComputeMetricsMRR(t *testing.T) {
	// First relevant result at rank 2 => MRR = 0.5.
	results := map[string][]RankedResult{
		"q1": {{MemoryID: "x", Relevant: false}, {MemoryID: "a", Relevant: true}},
	}
	m := ComputeMetrics(results, 10)
	if math.Abs(m.MRR-0.5) > 1e-9 {
		t.Errorf("MRR = %v, want 0.5", m.MRR)
	}
}

func TestComputeMetricsPrecisionRecall(t *testing.T) {
	// 2 relevant, 2 irrelevant in top 4 => P@4 = 0.5, R@4 = 1.0.
	results := map[string][]RankedResult{
		"q1": {
			{MemoryID: "a", Relevant: true},
			{MemoryID: "b", Relevant: false},
			{MemoryID: "c", Relevant: true},
			{MemoryID: "d", Relevant: false},
		},
	}
	m := ComputeMetrics(results, 4)
	if math.Abs(m.PrecisionAtK-0.5) > 1e-9 {
		t.Errorf("P@4 = %v, want 0.5", m.PrecisionAtK)
	}
	if math.Abs(m.RecallAtK-1.0) > 1e-9 {
		t.Errorf("R@4 = %v, want 1.0", m.RecallAtK)
	}
}

func TestComputeMetricsEmpty(t *testing.T) {
	m := ComputeMetrics(map[string][]RankedResult{}, 10)
	if m.Queries != 0 {
		t.Errorf("empty results should have 0 queries, got %d", m.Queries)
	}
}
