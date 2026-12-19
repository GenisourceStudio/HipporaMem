package evaluation

import (
	"fmt"
	"math"
)

type RepeatedMetricSummary struct {
	Samples int `json:"samples"`
	Mean float64 `json:"mean"`
	StdDev float64 `json:"std_dev"`
	Min float64 `json:"min"`
	Max float64 `json:"max"`
	CI95Lower float64 `json:"ci95_lower"`
	CI95Upper float64 `json:"ci95_upper"`
}

type RepeatedSummary struct {
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	CalibrationBins int `json:"calibration_bins"`
	Runs int `json:"runs"`
	Metrics map[string]RepeatedMetricSummary `json:"metrics"`
}

// SummarizeRepeatedReports calculates across-run mean, sample standard deviation,
// and a two-sided 95% Student-t confidence interval for each overall metric.
func SummarizeRepeatedReports(reports []Report) (RepeatedSummary, error) {
	if len(reports) < 2 { return RepeatedSummary{}, fmt.Errorf("at least two repeated reports are required") }
	first := reports[0]
	if first.Experiment.DatasetVersion == "" || first.DatasetFingerprint == "" || first.CalibrationBins < 1 {
		return RepeatedSummary{}, fmt.Errorf("report 1 is missing dataset identity or calibration metadata")
	}
	if err := validateDatasetKind(first.DatasetKind); err != nil { return RepeatedSummary{}, fmt.Errorf("report 1: %w", err) }
	values := map[string][]float64{
		"action_accuracy": {}, "target_selection_accuracy": {},
		"mutation_false_positives": {}, "mutation_false_negatives": {},
		"confidence_brier_score": {}, "confidence_ece": {},
	}
	for i, report := range reports {
		if report.DatasetKind != first.DatasetKind ||
			report.Experiment.DatasetVersion != first.Experiment.DatasetVersion ||
			report.DatasetFingerprint != first.DatasetFingerprint ||
			report.CalibrationBins != first.CalibrationBins ||
			report.Overall.Total != first.Overall.Total ||
			report.Overall.SurvivorSamples != first.Overall.SurvivorSamples {
			return RepeatedSummary{}, fmt.Errorf("report %d does not match repeated experiment dataset or evaluation parameters", i+1)
		}
		m := report.Overall
		values["action_accuracy"] = append(values["action_accuracy"],m.ActionAccuracy)
		values["target_selection_accuracy"] = append(values["target_selection_accuracy"],m.TargetSelectionAccuracy)
		if m.SurvivorSamples > 0 { values["survivor_selection_accuracy"] = append(values["survivor_selection_accuracy"],m.SurvivorSelectionAccuracy) }
		values["mutation_false_positives"] = append(values["mutation_false_positives"],float64(m.MutationFalsePositives))
		values["mutation_false_negatives"] = append(values["mutation_false_negatives"],float64(m.MutationFalseNegatives))
		values["confidence_brier_score"] = append(values["confidence_brier_score"],m.ConfidenceBrierScore)
		values["confidence_ece"] = append(values["confidence_ece"],m.ConfidenceECE)
	}
	summary := RepeatedSummary{DatasetKind:first.DatasetKind,DatasetVersion:first.Experiment.DatasetVersion,DatasetFingerprint:first.DatasetFingerprint,CalibrationBins:first.CalibrationBins,Runs:len(reports),Metrics:map[string]RepeatedMetricSummary{}}
	for name, series := range values {
		summary.Metrics[name] = summarizeSeries(series)
	}
	return summary,nil
}

func summarizeSeries(values []float64) RepeatedMetricSummary {
	n:=float64(len(values))
	mean:=0.0
	min,max:=values[0],values[0]
	for _,v:=range values { mean+=v; if v<min {min=v}; if v>max {max=v} }
	mean/=n
	var sumSquares float64
	for _,v:=range values { d:=v-mean; sumSquares+=d*d }
	stddev:=math.Sqrt(sumSquares/(n-1))
	margin:=studentT95(len(values)-1)*stddev/math.Sqrt(n)
	return RepeatedMetricSummary{Samples:len(values),Mean:mean,StdDev:stddev,Min:min,Max:max,CI95Lower:mean-margin,CI95Upper:mean+margin}
}

func studentT95(df int) float64 {
	critical:=[]float64{0,12.706,4.303,3.182,2.776,2.571,2.447,2.365,2.306,2.262,2.228,2.201,2.179,2.160,2.145,2.131,2.120,2.110,2.101,2.093,2.086,2.080,2.074,2.069,2.064,2.060,2.056,2.052,2.048,2.045,2.042}
	if df < 1 { return math.NaN() }
	if df < len(critical) { return critical[df] }
	return 1.96
}
