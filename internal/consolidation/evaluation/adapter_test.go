package evaluation

import (
	"testing"
	"hippora/internal/benchmark"
)

func TestToMetricSnapshot(t *testing.T) {
	report:=Report{DatasetKind:DatasetKindSynthetic,DatasetFingerprint:"fp",Experiment:Experiment{DatasetVersion:"v1"},Overall:Metrics{Total:10,CalibrationSamples:10,SurvivorSamples:4,ActionAccuracy:.8,ConfidenceECE:.1}}
	got,err:=ToMetricSnapshot("run-1",report)
	if err!=nil { t.Fatal(err) }
	if got.Domain!="consolidation" || got.Metrics["confidence_ece"].Direction!=benchmark.MetricLowerIsBetter || got.Metrics["survivor_selection_accuracy"].Samples!=4 { t.Fatalf("unexpected snapshot: %+v",got) }
}
