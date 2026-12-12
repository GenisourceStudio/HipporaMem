package benchmark

import (
	"fmt"
	"math"
	"sort"
)

type RepeatedMetricSummary struct {
	Runs int `json:"runs"`
	Mean float64 `json:"mean"`
	StdDev float64 `json:"std_dev"`
	Min float64 `json:"min"`
	Max float64 `json:"max"`
	CI95Lower float64 `json:"ci95_lower"`
	CI95Upper float64 `json:"ci95_upper"`
	CoefficientOfVariation *float64 `json:"coefficient_of_variation,omitempty"`
	Direction MetricDirection `json:"direction"`
	SamplesPerRun int `json:"samples_per_run"`
}

type RepeatedSummary struct {
	Domain string `json:"domain"`
	RunIDs []string `json:"run_ids"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	Metrics map[string]RepeatedMetricSummary `json:"metrics"`
}

type RepeatedMetricGate struct {
	MinMean *float64 `json:"min_mean,omitempty"`
	MaxMean *float64 `json:"max_mean,omitempty"`
	MaxStdDev *float64 `json:"max_std_dev,omitempty"`
	MaxCoefficientOfVariation *float64 `json:"max_coefficient_of_variation,omitempty"`
}

type RepeatedGateFailure struct {
	Metric string `json:"metric"`
	Actual float64 `json:"actual"`
	Operator string `json:"operator"`
	Threshold float64 `json:"threshold"`
}

// SummarizeSnapshots aggregates independent runs over an identical evaluation
// contract. The confidence interval is a two-sided 95% Student-t interval.
func SummarizeSnapshots(snapshots []MetricSnapshot) (RepeatedSummary, error) {
	if len(snapshots) < 2 { return RepeatedSummary{}, fmt.Errorf("at least two repeated runs are required") }
	first := snapshots[0]
	if first.Domain == "" || first.DatasetVersion == "" || first.DatasetFingerprint == "" || len(first.Metrics) == 0 {
		return RepeatedSummary{}, fmt.Errorf("first snapshot is missing domain, dataset identity, or metrics")
	}
	if err := ValidateDatasetKind(first.DatasetKind); err != nil { return RepeatedSummary{}, err }
	seen := map[string]bool{}
	values := make(map[string][]float64, len(first.Metrics))
	for name := range first.Metrics {
		if name == "" { return RepeatedSummary{}, fmt.Errorf("metric name cannot be empty") }
		values[name] = make([]float64, 0, len(snapshots))
	}
	runIDs := make([]string, 0, len(snapshots))
	names := make([]string, 0, len(first.Metrics))
	for name := range first.Metrics { names = append(names, name) }
	sort.Strings(names)
	for i, snapshot := range snapshots {
		if snapshot.Domain != first.Domain || snapshot.DatasetKind != first.DatasetKind ||
			snapshot.DatasetVersion != first.DatasetVersion || snapshot.DatasetFingerprint != first.DatasetFingerprint {
			return RepeatedSummary{}, fmt.Errorf("run %d does not match repeated evaluation domain or dataset provenance", i+1)
		}
		if snapshot.RunID == "" || seen[snapshot.RunID] { return RepeatedSummary{}, fmt.Errorf("run %d has an empty or duplicate run ID", i+1) }
		seen[snapshot.RunID] = true
		if len(snapshot.Metrics) != len(first.Metrics) { return RepeatedSummary{}, fmt.Errorf("run %q metric set mismatch", snapshot.RunID) }
		for _, name := range names {
			base := first.Metrics[name]
			metric, ok := snapshot.Metrics[name]
			if !ok || metric.Direction != base.Direction || metric.Samples != base.Samples ||
				(metric.Direction != MetricHigherIsBetter && metric.Direction != MetricLowerIsBetter) ||
				metric.Samples < 0 || !finite(metric.Value) {
				return RepeatedSummary{}, fmt.Errorf("run %q metric %q violates the repeated metric contract", snapshot.RunID, name)
			}
			values[name] = append(values[name], metric.Value)
		}
		runIDs = append(runIDs, snapshot.RunID)
	}
	summary := RepeatedSummary{Domain:first.Domain,RunIDs:runIDs,DatasetKind:first.DatasetKind,DatasetVersion:first.DatasetVersion,DatasetFingerprint:first.DatasetFingerprint,Metrics:make(map[string]RepeatedMetricSummary,len(values))}
	for _, name := range names {
		series := values[name]
		n := float64(len(series))
		mean, min, max := 0.0, series[0], series[0]
		for _, value := range series { mean += value; if value < min { min = value }; if value > max { max = value } }
		mean /= n
		var sumSquares float64
		for _, value := range series { delta := value-mean; sumSquares += delta*delta }
		stddev := math.Sqrt(sumSquares/(n-1))
		if !finite(mean) || !finite(stddev) { return RepeatedSummary{}, fmt.Errorf("metric %q produced non-finite summary statistics", name) }
		margin := studentT95(len(series)-1)*stddev/math.Sqrt(n)
		if !finite(margin) { return RepeatedSummary{}, fmt.Errorf("metric %q produced a non-finite confidence interval", name) }
		var cv *float64
		if mean != 0 { value := stddev/math.Abs(mean); cv = &value }
		summary.Metrics[name] = RepeatedMetricSummary{Runs:len(series),Mean:mean,StdDev:stddev,Min:min,Max:max,CI95Lower:mean-margin,CI95Upper:mean+margin,CoefficientOfVariation:cv,Direction:first.Metrics[name].Direction,SamplesPerRun:first.Metrics[name].Samples}
	}
	return summary,nil
}

// EvaluateRepeatedGates applies mean-quality and run-to-run stability limits.
// A CV gate is invalid when the mean is zero because CV is undefined.
func EvaluateRepeatedGates(summary RepeatedSummary, gates map[string]RepeatedMetricGate) ([]RepeatedGateFailure, error) {
	failures := []RepeatedGateFailure{}
	names := make([]string,0,len(gates))
	for name := range gates { names = append(names,name) }
	sort.Strings(names)
	for _, name := range names {
		metric, ok := summary.Metrics[name]
		if !ok { return nil, fmt.Errorf("repeated quality gate references unknown metric %q",name) }
		gate := gates[name]
		thresholds := []struct{ value *float64; operator string; actual float64; check func(float64,float64) bool }{
			{gate.MinMean,">=",metric.Mean,func(a,b float64)bool{return a<b}},
			{gate.MaxMean,"<=",metric.Mean,func(a,b float64)bool{return a>b}},
			{gate.MaxStdDev,"<=",metric.StdDev,func(a,b float64)bool{return a>b}},
		}
		if gate.MinMean==nil && gate.MaxMean==nil && gate.MaxStdDev==nil && gate.MaxCoefficientOfVariation==nil {
			return nil,fmt.Errorf("repeated quality gate for %q has no threshold",name)
		}
		if gate.MinMean!=nil && gate.MaxMean!=nil && *gate.MinMean>*gate.MaxMean { return nil,fmt.Errorf("minimum mean exceeds maximum mean for %q",name) }
		if gate.MaxStdDev!=nil && *gate.MaxStdDev<0 { return nil,fmt.Errorf("maximum standard deviation for %q must be non-negative",name) }
		for _, item := range thresholds {
			if item.value==nil { continue }
			if !finite(*item.value) { return nil,fmt.Errorf("repeated quality gate threshold for %q is not finite",name) }
			if item.check(item.actual,*item.value) { failures=append(failures,RepeatedGateFailure{Metric:name,Actual:item.actual,Operator:item.operator,Threshold:*item.value}) }
		}
		if gate.MaxCoefficientOfVariation!=nil {
			if !finite(*gate.MaxCoefficientOfVariation) || *gate.MaxCoefficientOfVariation<0 { return nil,fmt.Errorf("coefficient-of-variation threshold for %q must be finite and non-negative",name) }
			if metric.CoefficientOfVariation==nil { return nil,fmt.Errorf("coefficient of variation is undefined for metric %q with zero mean",name) }
			if *metric.CoefficientOfVariation>*gate.MaxCoefficientOfVariation { failures=append(failures,RepeatedGateFailure{Metric:name,Actual:*metric.CoefficientOfVariation,Operator:"<=",Threshold:*gate.MaxCoefficientOfVariation}) }
		}
	}
	return failures,nil
}

func studentT95(df int) float64 {
	critical := []float64{0,12.706,4.303,3.182,2.776,2.571,2.447,2.365,2.306,2.262,2.228,2.201,2.179,2.160,2.145,2.131,2.120,2.110,2.101,2.093,2.086,2.080,2.074,2.069,2.064,2.060,2.056,2.052,2.048,2.045,2.042}
	if df < 1 { return math.NaN() }
	if df < len(critical) { return critical[df] }
	return 1.96
}
