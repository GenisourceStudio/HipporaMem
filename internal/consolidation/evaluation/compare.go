package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

type MetricDelta struct {
	Baseline float64 `json:"baseline"`
	Candidate float64 `json:"candidate"`
	Absolute float64 `json:"absolute_delta"`
	Relative *float64 `json:"relative_delta,omitempty"`
	Direction string `json:"preferred_direction"`
	Regression bool `json:"regression"`
}

type Comparison struct {
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	CalibrationBins int `json:"calibration_bins"`
	Metrics map[string]MetricDelta `json:"metrics"`
}

type QualityGates struct {
	MinActionAccuracy *float64 `json:"min_action_accuracy,omitempty"`
	MinTargetSelectionAccuracy *float64 `json:"min_target_selection_accuracy,omitempty"`
	MinSurvivorSelectionAccuracy *float64 `json:"min_survivor_selection_accuracy,omitempty"`
	MaxMutationFalsePositives *float64 `json:"max_mutation_false_positives,omitempty"`
	MaxMutationFalseNegatives *float64 `json:"max_mutation_false_negatives,omitempty"`
	MaxConfidenceBrierScore *float64 `json:"max_confidence_brier_score,omitempty"`
	MaxConfidenceECE *float64 `json:"max_confidence_ece,omitempty"`
}

type GateFailure struct {
	Metric string `json:"metric"`
	Actual float64 `json:"actual"`
	Operator string `json:"operator"`
	Threshold float64 `json:"threshold"`
}

func DatasetFingerprint(dataset Dataset) (string, error) {
	cases := append([]Case(nil), dataset.Cases...)
	sort.Slice(cases, func(i,j int) bool { return cases[i].ID < cases[j].ID })
	payload, err := json.Marshal(cases)
	if err != nil { return "", err }
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func CompareReports(baseline, candidate Report) (Comparison, error) {
	if err := validateDatasetKind(baseline.DatasetKind); err != nil { return Comparison{}, fmt.Errorf("baseline report: %w", err) }
	if err := validateDatasetKind(candidate.DatasetKind); err != nil { return Comparison{}, fmt.Errorf("candidate report: %w", err) }
	if baseline.DatasetKind != candidate.DatasetKind {
		return Comparison{}, fmt.Errorf("dataset kind mismatch: baseline=%q candidate=%q; cross-kind comparisons are prohibited", baseline.DatasetKind, candidate.DatasetKind)
	}
	if baseline.Experiment.DatasetVersion == "" || candidate.Experiment.DatasetVersion == "" ||
		baseline.Experiment.DatasetVersion != candidate.Experiment.DatasetVersion {
		return Comparison{}, fmt.Errorf("dataset version mismatch: baseline=%q candidate=%q", baseline.Experiment.DatasetVersion, candidate.Experiment.DatasetVersion)
	}
	if baseline.DatasetFingerprint == "" || candidate.DatasetFingerprint == "" ||
		baseline.DatasetFingerprint != candidate.DatasetFingerprint {
		return Comparison{}, fmt.Errorf("dataset fingerprint mismatch")
	}
	if baseline.CalibrationBins < 1 || baseline.CalibrationBins != candidate.CalibrationBins {
		return Comparison{}, fmt.Errorf("calibration bin mismatch: baseline=%d candidate=%d", baseline.CalibrationBins, candidate.CalibrationBins)
	}
	if baseline.Overall.Total != candidate.Overall.Total || baseline.Overall.SurvivorSamples != candidate.Overall.SurvivorSamples {
		return Comparison{}, fmt.Errorf("evaluation sample count mismatch")
	}
	metrics := map[string]MetricDelta{}
	add := func(name string, b,c float64, higher bool) {
		delta := c-b
		var relative *float64
		if b != 0 { v:=delta/math.Abs(b); relative=&v }
		regression := delta < 0
		direction := "higher"
		if !higher { regression=delta>0; direction="lower" }
		metrics[name]=MetricDelta{Baseline:b,Candidate:c,Absolute:delta,Relative:relative,Direction:direction,Regression:regression}
	}
	b,c:=baseline.Overall,candidate.Overall
	add("action_accuracy",b.ActionAccuracy,c.ActionAccuracy,true)
	add("target_selection_accuracy",b.TargetSelectionAccuracy,c.TargetSelectionAccuracy,true)
	if b.SurvivorSamples > 0 { add("survivor_selection_accuracy",b.SurvivorSelectionAccuracy,c.SurvivorSelectionAccuracy,true) }
	add("mutation_false_positives",float64(b.MutationFalsePositives),float64(c.MutationFalsePositives),false)
	add("mutation_false_negatives",float64(b.MutationFalseNegatives),float64(c.MutationFalseNegatives),false)
	add("confidence_brier_score",b.ConfidenceBrierScore,c.ConfidenceBrierScore,false)
	add("confidence_ece",b.ConfidenceECE,c.ConfidenceECE,false)
	return Comparison{DatasetKind:candidate.DatasetKind,DatasetVersion:candidate.Experiment.DatasetVersion,DatasetFingerprint:candidate.DatasetFingerprint,CalibrationBins:candidate.CalibrationBins,Metrics:metrics},nil
}

func EvaluateQualityGates(m Metrics, gates QualityGates) []GateFailure {
	failures:=[]GateFailure{}
	check:=func(name,operator string,actual float64,threshold *float64) {
		if threshold==nil { return }
		failed:=actual < *threshold
		if operator=="<=" { failed=actual > *threshold }
		if failed { failures=append(failures,GateFailure{Metric:name,Actual:actual,Operator:operator,Threshold:*threshold}) }
	}
	check("action_accuracy",">=",m.ActionAccuracy,gates.MinActionAccuracy)
	check("target_selection_accuracy",">=",m.TargetSelectionAccuracy,gates.MinTargetSelectionAccuracy)
	if gates.MinSurvivorSelectionAccuracy != nil {
		if m.SurvivorSamples == 0 { failures=append(failures,GateFailure{Metric:"survivor_selection_accuracy",Actual:0,Operator:">=",Threshold:*gates.MinSurvivorSelectionAccuracy}) } else { check("survivor_selection_accuracy",">=",m.SurvivorSelectionAccuracy,gates.MinSurvivorSelectionAccuracy) }
	}
	check("mutation_false_positives","<=",float64(m.MutationFalsePositives),gates.MaxMutationFalsePositives)
	check("mutation_false_negatives","<=",float64(m.MutationFalseNegatives),gates.MaxMutationFalseNegatives)
	check("confidence_brier_score","<=",m.ConfidenceBrierScore,gates.MaxConfidenceBrierScore)
	check("confidence_ece","<=",m.ConfidenceECE,gates.MaxConfidenceECE)
	return failures
}
