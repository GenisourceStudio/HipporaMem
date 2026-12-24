package evaluation

import (
	"testing"
	"hippora/internal/benchmark"
)

func TestToMetricSnapshot(t *testing.T) {
	report:=Report{DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:Metrics{Queries:5,MRR:.8,AtK:[]CutoffMetrics{{K:5,Precision:.4,Recall:.6,NDCG:.7,HitRate:.9}}}}
	got,err:=ToMetricSnapshot("run-1",report)
	if err!=nil { t.Fatal(err) }
	if got.Domain!="retrieval" || got.Metrics["mrr"].Direction!=benchmark.MetricHigherIsBetter || got.Metrics["ndcg_at_5"].Samples!=5 { t.Fatalf("unexpected snapshot: %+v",got) }
}
