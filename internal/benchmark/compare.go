package benchmark

import (
	"fmt"
	"math"
	"sort"
)

type MetricDirection string

const (
	MetricHigherIsBetter MetricDirection = "higher_is_better"
	MetricLowerIsBetter MetricDirection = "lower_is_better"
)

type MetricValue struct {
	Value float64 `json:"value"`
	Direction MetricDirection `json:"direction"`
	Samples int `json:"samples"`
}

type MetricSnapshot struct {
	Domain string `json:"domain"`
	RunID string `json:"run_id"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	Metrics map[string]MetricValue `json:"metrics"`
}

type MetricDelta struct {
	Baseline float64 `json:"baseline"`
	Candidate float64 `json:"candidate"`
	AbsoluteDelta float64 `json:"absolute_delta"`
	RelativeDelta *float64 `json:"relative_delta,omitempty"`
	Direction MetricDirection `json:"direction"`
	Regression bool `json:"regression"`
	Samples int `json:"samples"`
}

type Comparison struct {
	Domain string `json:"domain"`
	BaselineRunID string `json:"baseline_run_id"`
	CandidateRunID string `json:"candidate_run_id"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	Metrics map[string]MetricDelta `json:"metrics"`
}

type MetricGate struct {
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

type GateFailure struct {
	Metric string `json:"metric"`
	Actual float64 `json:"actual"`
	Operator string `json:"operator"`
	Threshold float64 `json:"threshold"`
}

// CompareSnapshots compares metrics only when both snapshots describe the same
// domain, dataset provenance, and metric contract.
func CompareSnapshots(baseline, candidate MetricSnapshot) (Comparison, error) {
	if baseline.Domain == "" || candidate.Domain == "" || baseline.Domain != candidate.Domain {
		return Comparison{}, fmt.Errorf("evaluation domain mismatch: baseline=%q candidate=%q", baseline.Domain, candidate.Domain)
	}
	if baseline.RunID == "" || candidate.RunID == "" || baseline.RunID == candidate.RunID {
		return Comparison{}, fmt.Errorf("distinct baseline and candidate run IDs are required")
	}
	if err := ValidateDatasetKind(baseline.DatasetKind); err != nil { return Comparison{}, fmt.Errorf("baseline: %w", err) }
	if err := ValidateDatasetKind(candidate.DatasetKind); err != nil { return Comparison{}, fmt.Errorf("candidate: %w", err) }
	if baseline.DatasetKind != candidate.DatasetKind { return Comparison{}, fmt.Errorf("dataset kind mismatch: baseline=%q candidate=%q", baseline.DatasetKind, candidate.DatasetKind) }
	if baseline.DatasetVersion == "" || baseline.DatasetVersion != candidate.DatasetVersion { return Comparison{}, fmt.Errorf("dataset version mismatch: baseline=%q candidate=%q", baseline.DatasetVersion, candidate.DatasetVersion) }
	if baseline.DatasetFingerprint == "" || baseline.DatasetFingerprint != candidate.DatasetFingerprint { return Comparison{}, fmt.Errorf("dataset fingerprint mismatch") }
	if len(baseline.Metrics) == 0 || len(baseline.Metrics) != len(candidate.Metrics) { return Comparison{}, fmt.Errorf("metric set mismatch") }
	deltas := make(map[string]MetricDelta, len(baseline.Metrics))
	for name, b := range baseline.Metrics {
		c, ok := candidate.Metrics[name]
		if !ok { return Comparison{}, fmt.Errorf("candidate is missing metric %q", name) }
		if name == "" || !finite(b.Value) || !finite(c.Value) { return Comparison{}, fmt.Errorf("metric %q has an invalid name or non-finite value", name) }
		if b.Direction != MetricHigherIsBetter && b.Direction != MetricLowerIsBetter { return Comparison{}, fmt.Errorf("metric %q has invalid direction %q", name, b.Direction) }
		if b.Direction != c.Direction { return Comparison{}, fmt.Errorf("metric %q direction mismatch", name) }
		if b.Samples < 0 || b.Samples != c.Samples { return Comparison{}, fmt.Errorf("metric %q sample count mismatch: baseline=%d candidate=%d", name, b.Samples, c.Samples) }
		delta := c.Value - b.Value
		var relative *float64
		if b.Value != 0 { value := delta / math.Abs(b.Value); relative = &value }
		regression := delta < 0
		if b.Direction == MetricLowerIsBetter { regression = delta > 0 }
		deltas[name] = MetricDelta{Baseline:b.Value,Candidate:c.Value,AbsoluteDelta:delta,RelativeDelta:relative,Direction:b.Direction,Regression:regression,Samples:b.Samples}
	}
	for name := range candidate.Metrics { if _, ok := baseline.Metrics[name]; !ok { return Comparison{}, fmt.Errorf("baseline is missing metric %q", name) } }
	return Comparison{Domain:baseline.Domain,BaselineRunID:baseline.RunID,CandidateRunID:candidate.RunID,DatasetKind:baseline.DatasetKind,DatasetVersion:baseline.DatasetVersion,DatasetFingerprint:baseline.DatasetFingerprint,Metrics:deltas},nil
}

// EvaluateMetricGates validates and evaluates per-domain thresholds against a
// candidate snapshot. Missing metrics and invalid thresholds fail closed.
func EvaluateMetricGates(snapshot MetricSnapshot, gates map[string]MetricGate) ([]GateFailure, error) {
	failures := []GateFailure{}
	names := make([]string, 0, len(gates))
	for name := range gates { names = append(names, name) }
	sort.Strings(names)
	for _, name := range names {
		metric, ok := snapshot.Metrics[name]
		if !ok { return nil, fmt.Errorf("quality gate references unknown metric %q", name) }
		if !finite(metric.Value) { return nil, fmt.Errorf("quality gate metric %q is not finite", name) }
		gate := gates[name]
		if gate.Min == nil && gate.Max == nil { return nil, fmt.Errorf("quality gate for %q has no threshold", name) }
		if gate.Min != nil && !finite(*gate.Min) { return nil, fmt.Errorf("quality gate minimum for %q is not finite", name) }
		if gate.Max != nil && !finite(*gate.Max) { return nil, fmt.Errorf("quality gate maximum for %q is not finite", name) }
		if gate.Min != nil && gate.Max != nil && *gate.Min > *gate.Max { return nil, fmt.Errorf("quality gate minimum exceeds maximum for %q", name) }
		if gate.Min != nil && metric.Value < *gate.Min { failures = append(failures, GateFailure{Metric:name,Actual:metric.Value,Operator:">=",Threshold:*gate.Min}) }
		if gate.Max != nil && metric.Value > *gate.Max { failures = append(failures, GateFailure{Metric:name,Actual:metric.Value,Operator:"<=",Threshold:*gate.Max}) }
	}
	return failures, nil
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
