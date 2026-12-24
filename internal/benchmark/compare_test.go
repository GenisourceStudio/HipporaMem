package benchmark

import "testing"

func ptr(v float64) *float64 { return &v }

func snapshot(run string, mrr, ece float64) MetricSnapshot {
	return MetricSnapshot{Domain:"retrieval",RunID:run,DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:map[string]MetricValue{
		"mrr":{Value:mrr,Direction:MetricHigherIsBetter,Samples:20},
		"ece":{Value:ece,Direction:MetricLowerIsBetter,Samples:20},
	}}
}

func TestCompareSnapshotsDirectionAndRegression(t *testing.T) {
	got, err := CompareSnapshots(snapshot("base",.8,.1),snapshot("candidate",.7,.12))
	if err != nil { t.Fatal(err) }
	if !got.Metrics["mrr"].Regression || !got.Metrics["ece"].Regression { t.Fatalf("expected both regressions: %+v",got.Metrics) }
	if got.Metrics["mrr"].AbsoluteDelta >= 0 || got.Metrics["ece"].AbsoluteDelta <= 0 { t.Fatalf("unexpected deltas: %+v",got.Metrics) }
}

func TestCompareSnapshotsRejectsCrossDomainAndProvenance(t *testing.T) {
	base,candidate:=snapshot("base",.8,.1),snapshot("candidate",.9,.08)
	candidate.Domain="consolidation"
	if _,err:=CompareSnapshots(base,candidate);err==nil { t.Fatal("expected cross-domain comparison rejection") }
	candidate= snapshot("candidate",.9,.08); candidate.DatasetFingerprint="other"
	if _,err:=CompareSnapshots(base,candidate);err==nil { t.Fatal("expected fingerprint mismatch") }
}

func TestEvaluateMetricGates(t *testing.T) {
	s:=snapshot("candidate",.75,.15)
	failures,err:=EvaluateMetricGates(s,map[string]MetricGate{"mrr":{Min:ptr(.8)},"ece":{Max:ptr(.1)}})
	if err!=nil { t.Fatal(err) }
	if len(failures)!=2 { t.Fatalf("expected two gate failures, got %+v",failures) }
	if _,err:=EvaluateMetricGates(s,map[string]MetricGate{"unknown":{Min:ptr(0)}});err==nil { t.Fatal("expected unknown metric error") }
}
