package evaluation

import (
	"fmt"
	"hippora/internal/benchmark"
)

// ToMetricSnapshot adapts consolidation metrics while preserving metric
// direction and the population used to calculate each metric.
func ToMetricSnapshot(runID string, report Report) (benchmark.MetricSnapshot, error) {
	if runID == "" || report.Experiment.DatasetVersion == "" || report.DatasetFingerprint == "" || report.Overall.Total < 1 {
		return benchmark.MetricSnapshot{}, fmt.Errorf("consolidation report is missing run or dataset metadata")
	}
	m:=report.Overall
	metrics:=map[string]benchmark.MetricValue{
		"action_accuracy":{Value:m.ActionAccuracy,Direction:benchmark.MetricHigherIsBetter,Samples:m.Total},
		"target_selection_accuracy":{Value:m.TargetSelectionAccuracy,Direction:benchmark.MetricHigherIsBetter,Samples:m.Total},
		"mutation_false_positives":{Value:float64(m.MutationFalsePositives),Direction:benchmark.MetricLowerIsBetter,Samples:m.Total},
		"mutation_false_negatives":{Value:float64(m.MutationFalseNegatives),Direction:benchmark.MetricLowerIsBetter,Samples:m.Total},
		"confidence_brier_score":{Value:m.ConfidenceBrierScore,Direction:benchmark.MetricLowerIsBetter,Samples:m.CalibrationSamples},
		"confidence_ece":{Value:m.ConfidenceECE,Direction:benchmark.MetricLowerIsBetter,Samples:m.CalibrationSamples},
	}
	if m.SurvivorSamples>0 { metrics["survivor_selection_accuracy"]=benchmark.MetricValue{Value:m.SurvivorSelectionAccuracy,Direction:benchmark.MetricHigherIsBetter,Samples:m.SurvivorSamples} }
	return benchmark.MetricSnapshot{Domain:"consolidation",RunID:runID,DatasetKind:report.DatasetKind,DatasetVersion:report.Experiment.DatasetVersion,DatasetFingerprint:report.DatasetFingerprint,Metrics:metrics},nil
}
