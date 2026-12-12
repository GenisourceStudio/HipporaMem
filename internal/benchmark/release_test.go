package benchmark

import "testing"

func TestDecideReleaseApprovedWithSufficientEvidence(t *testing.T) {
	min := 0.8
	policy := ReleasePolicy{MinRepeatedRuns: 3, MinSamplesPerRun: 20, RejectOnRegression: true, ConfidenceGates: map[string]MetricGate{"mrr": {Min: &min}}}
	repeated := RepeatedSummary{Domain: "retrieval", RunIDs: []string{"a", "b", "c"}, DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]RepeatedMetricSummary{"mrr": {Direction: MetricHigherIsBetter, SamplesPerRun: 25, CI95Lower: .82, CI95Upper: .91}}}
	comparisons := []Comparison{
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "a", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "b", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "c", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
	}
	got, err := DecideRelease(comparisons, repeated, nil, nil, policy)
	if err != nil { t.Fatal(err) }
	if got.Status != ReleaseApproved { t.Fatalf("expected approved, got %+v", got) }
}

func TestDecideReleaseConfidenceOverlapIsInconclusive(t *testing.T) {
	min := 0.8
	policy := ReleasePolicy{MinRepeatedRuns: 2, ConfidenceGates: map[string]MetricGate{"mrr": {Min: &min}}}
	repeated := RepeatedSummary{Domain: "retrieval", RunIDs: []string{"a", "b"}, DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]RepeatedMetricSummary{"mrr": {Direction: MetricHigherIsBetter, SamplesPerRun: 10, CI95Lower: .75, CI95Upper: .85}}}
	comparisons := []Comparison{
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "a", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "b", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
	}
	got, err := DecideRelease(comparisons, repeated, nil, nil, policy)
	if err != nil { t.Fatal(err) }
	if got.Status != ReleaseInconclusive { t.Fatalf("expected inconclusive, got %+v", got) }
}

func TestDecideReleaseRegressionRejects(t *testing.T) {
	policy := ReleasePolicy{MinRepeatedRuns: 2, RejectOnRegression: true}
	repeated := RepeatedSummary{Domain: "retrieval", RunIDs: []string{"a", "b"}, DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]RepeatedMetricSummary{"mrr": {Direction: MetricHigherIsBetter, SamplesPerRun: 10}}}
	comparisons := []Comparison{
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "a", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "b", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: true}}},
	}
	got, err := DecideRelease(comparisons, repeated, nil, nil, policy)
	if err != nil { t.Fatal(err) }
	if got.Status != ReleaseRejected { t.Fatalf("expected rejected, got %+v", got) }
}

func TestDecideReleaseInsufficientSamplesIsInconclusive(t *testing.T) {
	min := 0.8
	policy := ReleasePolicy{MinRepeatedRuns: 2, MinSamplesPerRun: 50, ConfidenceGates: map[string]MetricGate{"mrr": {Min: &min}}}
	repeated := RepeatedSummary{Domain: "retrieval", RunIDs: []string{"a", "b"}, DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]RepeatedMetricSummary{"mrr": {Direction: MetricHigherIsBetter, SamplesPerRun: 20, CI95Lower: .9, CI95Upper: .95}}}
	comparisons := []Comparison{
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "a", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
		{Domain: "retrieval", BaselineRunID: "baseline", CandidateRunID: "b", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"mrr": {Regression: false}}},
	}
	got, err := DecideRelease(comparisons, repeated, nil, nil, policy)
	if err != nil { t.Fatal(err) }
	if got.Status != ReleaseInconclusive { t.Fatalf("expected inconclusive, got %+v", got) }
}

func TestDecideReleaseLowerIsBetterConfidenceGate(t *testing.T) {
	max := .1
	policy := ReleasePolicy{MinRepeatedRuns: 2, ConfidenceGates: map[string]MetricGate{"ece": {Max: &max}}}
	repeated := RepeatedSummary{Domain: "consolidation", RunIDs: []string{"a", "b"}, DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]RepeatedMetricSummary{"ece": {Direction: MetricLowerIsBetter, SamplesPerRun: 100, CI95Lower: .04, CI95Upper: .08}}}
	comparisons := []Comparison{
		{Domain: "consolidation", BaselineRunID: "baseline", CandidateRunID: "a", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"ece": {Regression: false}}},
		{Domain: "consolidation", BaselineRunID: "baseline", CandidateRunID: "b", DatasetKind: DatasetKindSynthetic, DatasetVersion: "v1", DatasetFingerprint: "fp", Metrics: map[string]MetricDelta{"ece": {Regression: false}}},
	}
	got, err := DecideRelease(comparisons, repeated, nil, nil, policy)
	if err != nil { t.Fatal(err) }
	if got.Status != ReleaseApproved { t.Fatalf("expected approved, got %+v", got) }
}
