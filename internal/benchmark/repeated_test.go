package benchmark

import "testing"

func floatPtr(v float64) *float64 { return &v }

func repeatedFixture() []MetricSnapshot {
	makeSnapshot := func(id string) MetricSnapshot {
		return MetricSnapshot{Domain:"retrieval",RunID:id,DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:map[string]MetricValue{
			"mrr":{Direction:MetricHigherIsBetter,Samples:10},
			"ece":{Direction:MetricLowerIsBetter,Samples:10},
		}}
	}
	a,b,c := makeSnapshot("run-a"),makeSnapshot("run-b"),makeSnapshot("run-c")
	a.Metrics["mrr"] = MetricValue{Value:.8,Direction:MetricHigherIsBetter,Samples:10}
	b.Metrics["mrr"] = MetricValue{Value:.7,Direction:MetricHigherIsBetter,Samples:10}
	c.Metrics["mrr"] = MetricValue{Value:.9,Direction:MetricHigherIsBetter,Samples:10}
	a.Metrics["ece"] = MetricValue{Value:.1,Direction:MetricLowerIsBetter,Samples:10}
	b.Metrics["ece"] = MetricValue{Value:.2,Direction:MetricLowerIsBetter,Samples:10}
	c.Metrics["ece"] = MetricValue{Value:.15,Direction:MetricLowerIsBetter,Samples:10}
	return []MetricSnapshot{a,b,c}
}

func TestSummarizeSnapshots(t *testing.T) {
	got,err:=SummarizeSnapshots(repeatedFixture())
	if err!=nil { t.Fatal(err) }
	m:=got.Metrics["mrr"]
	if got.Domain!="retrieval" || len(got.RunIDs)!=3 || m.Runs!=3 || m.Mean<.799 || m.Mean>.801 || m.StdDev<=0 || m.CI95Lower>=m.Mean || m.CI95Upper<=m.Mean || m.CoefficientOfVariation==nil {
		t.Fatalf("unexpected repeated summary: %+v",got)
	}
}

func TestSummarizeSnapshotsRejectsInvalidGroups(t *testing.T) {
	fixture:=repeatedFixture()
	if _,err:=SummarizeSnapshots(fixture[:1]);err==nil { t.Fatal("expected minimum run count error") }
	fixture[2].DatasetFingerprint="other"
	if _,err:=SummarizeSnapshots(fixture);err==nil { t.Fatal("expected dataset provenance mismatch") }
	fixture=repeatedFixture()
	fixture[2].RunID=fixture[1].RunID
	if _,err:=SummarizeSnapshots(fixture);err==nil { t.Fatal("expected duplicate run ID error") }
	fixture=repeatedFixture()
	fixture[2].Metrics["mrr"]=MetricValue{Value:.9,Direction:MetricLowerIsBetter,Samples:10}
	if _,err:=SummarizeSnapshots(fixture);err==nil { t.Fatal("expected metric direction mismatch") }
}

func TestEvaluateRepeatedGates(t *testing.T) {
	summary,err:=SummarizeSnapshots(repeatedFixture())
	if err!=nil { t.Fatal(err) }
	failures,err:=EvaluateRepeatedGates(summary,map[string]RepeatedMetricGate{
		"mrr":{MinMean:floatPtr(.85),MaxStdDev:floatPtr(.2)},
		"ece":{MaxMean:floatPtr(.12)},
	})
	if err!=nil { t.Fatal(err) }
	if len(failures)!=2 { t.Fatalf("expected two gate failures, got %+v",failures) }
	if _,err:=EvaluateRepeatedGates(summary,map[string]RepeatedMetricGate{"unknown":{MinMean:floatPtr(0)}});err==nil { t.Fatal("expected unknown metric error") }
}

func TestEvaluateRepeatedGatesRejectsUndefinedCV(t *testing.T) {
	fixture:=repeatedFixture()
	for i:=range fixture { fixture[i].Metrics["mrr"]=MetricValue{Value:0,Direction:MetricHigherIsBetter,Samples:10} }
	summary,err:=SummarizeSnapshots(fixture)
	if err!=nil { t.Fatal(err) }
	if _,err:=EvaluateRepeatedGates(summary,map[string]RepeatedMetricGate{"mrr":{MaxCoefficientOfVariation:floatPtr(.1)}});err==nil { t.Fatal("expected undefined CV error") }
}
