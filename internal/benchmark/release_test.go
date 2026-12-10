package benchmark

import "testing"

func TestDecideReleaseApprovedWithSufficientEvidence(t *testing.T) {
	min:=0.8
	policy:=ReleasePolicy{MinRepeatedRuns:3,MinSamplesPerRun:20,RejectOnRegression:true,ConfidenceGates:map[string]MetricGate{"mrr":{Min:&min}}}
	comparison:=Comparison{CandidateRunID:"candidate",Metrics:map[string]MetricDelta{"mrr":{Regression:false}}}
	repeated:=RepeatedSummary{Domain:"retrieval",RunIDs:[]string{"a","b","c"},Metrics:map[string]RepeatedMetricSummary{"mrr":{Direction:MetricHigherIsBetter,SamplesPerRun:25,CI95Lower:.82,CI95Upper:.91}}}
	got,err:=DecideRelease([]Comparison{comparison},repeated,nil,nil,policy)
	if err!=nil{t.Fatal(err)}
	if got.Status!=ReleaseApproved{t.Fatalf("expected approved, got %+v",got)}
}

func TestDecideReleaseConfidenceOverlapIsInconclusive(t *testing.T) {
	min:=0.8
	policy:=ReleasePolicy{MinRepeatedRuns:2,ConfidenceGates:map[string]MetricGate{"mrr":{Min:&min}}}
	repeated:=RepeatedSummary{Domain:"retrieval",RunIDs:[]string{"a","b"},Metrics:map[string]RepeatedMetricSummary{"mrr":{Direction:MetricHigherIsBetter,SamplesPerRun:10,CI95Lower:.75,CI95Upper:.85}}}
	got,err:=DecideRelease([]Comparison{{Metrics:map[string]MetricDelta{}}},repeated,nil,nil,policy)
	if err!=nil{t.Fatal(err)}
	if got.Status!=ReleaseInconclusive{t.Fatalf("expected inconclusive, got %+v",got)}
}

func TestDecideReleaseRegressionRejects(t *testing.T) {
	policy:=ReleasePolicy{MinRepeatedRuns:2,RejectOnRegression:true}
	repeated:=RepeatedSummary{Domain:"retrieval",RunIDs:[]string{"a","b"}}
	comparison:=Comparison{CandidateRunID:"b",Metrics:map[string]MetricDelta{"mrr":{Regression:true}}}
	got,err:=DecideRelease([]Comparison{comparison},repeated,nil,nil,policy)
	if err!=nil{t.Fatal(err)}
	if got.Status!=ReleaseRejected{t.Fatalf("expected rejected, got %+v",got)}
}

func TestDecideReleaseInsufficientSamplesIsInconclusive(t *testing.T) {
	min:=0.8
	policy:=ReleasePolicy{MinRepeatedRuns:2,MinSamplesPerRun:50,ConfidenceGates:map[string]MetricGate{"mrr":{Min:&min}}}
	repeated:=RepeatedSummary{Domain:"retrieval",RunIDs:[]string{"a","b"},Metrics:map[string]RepeatedMetricSummary{"mrr":{Direction:MetricHigherIsBetter,SamplesPerRun:20,CI95Lower:.9,CI95Upper:.95}}}
	got,err:=DecideRelease([]Comparison{{Metrics:map[string]MetricDelta{}}},repeated,nil,nil,policy)
	if err!=nil{t.Fatal(err)}
	if got.Status!=ReleaseInconclusive{t.Fatalf("expected inconclusive, got %+v",got)}
}

func TestDecideReleaseLowerIsBetterConfidenceGate(t *testing.T) {
	max:=.1
	policy:=ReleasePolicy{MinRepeatedRuns:2,ConfidenceGates:map[string]MetricGate{"ece":{Max:&max}}}
	repeated:=RepeatedSummary{Domain:"consolidation",RunIDs:[]string{"a","b"},Metrics:map[string]RepeatedMetricSummary{"ece":{Direction:MetricLowerIsBetter,SamplesPerRun:100,CI95Lower:.04,CI95Upper:.08}}}
	got,err:=DecideRelease([]Comparison{{Metrics:map[string]MetricDelta{}}},repeated,nil,nil,policy)
	if err!=nil{t.Fatal(err)}
	if got.Status!=ReleaseApproved{t.Fatalf("expected approved, got %+v",got)}
}
