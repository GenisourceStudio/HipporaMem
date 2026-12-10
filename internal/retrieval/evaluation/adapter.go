package evaluation

import (
	"fmt"
	"hippora/internal/benchmark"
)

// ToMetricSnapshot adapts retrieval-specific metrics to the domain-neutral
// comparison contract without changing their names or semantics.
func ToMetricSnapshot(runID string, report Report) (benchmark.MetricSnapshot, error) {
	if runID == "" || report.DatasetVersion == "" || report.DatasetFingerprint == "" || report.Metrics.Queries < 1 {
		return benchmark.MetricSnapshot{}, fmt.Errorf("retrieval report is missing run or dataset metadata")
	}
	metrics := map[string]benchmark.MetricValue{
		"mrr": {Value:report.Metrics.MRR,Direction:benchmark.MetricHigherIsBetter,Samples:report.Metrics.Queries},
	}
	for _, item := range report.Metrics.AtK {
		if item.K < 1 { return benchmark.MetricSnapshot{}, fmt.Errorf("invalid retrieval metric cutoff %d",item.K) }
		samples:=report.Metrics.Queries
		metrics[fmt.Sprintf("precision_at_%d",item.K)] = benchmark.MetricValue{Value:item.Precision,Direction:benchmark.MetricHigherIsBetter,Samples:samples}
		metrics[fmt.Sprintf("recall_at_%d",item.K)] = benchmark.MetricValue{Value:item.Recall,Direction:benchmark.MetricHigherIsBetter,Samples:samples}
		metrics[fmt.Sprintf("ndcg_at_%d",item.K)] = benchmark.MetricValue{Value:item.NDCG,Direction:benchmark.MetricHigherIsBetter,Samples:samples}
		metrics[fmt.Sprintf("hit_rate_at_%d",item.K)] = benchmark.MetricValue{Value:item.HitRate,Direction:benchmark.MetricHigherIsBetter,Samples:samples}
	}
	if len(metrics) == 0 { return benchmark.MetricSnapshot{}, fmt.Errorf("retrieval report contains no metrics") }
	return benchmark.MetricSnapshot{Domain:"retrieval",RunID:runID,DatasetKind:report.DatasetKind,DatasetVersion:report.DatasetVersion,DatasetFingerprint:report.DatasetFingerprint,Metrics:metrics},nil
}
