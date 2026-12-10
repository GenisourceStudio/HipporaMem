package benchmark

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEvaluationProfileValidationAndMatching(t *testing.T) {
	min:=0.8
	maxStd:=0.05
	profile:=EvaluationProfile{SchemaVersion:EvaluationProfileSchemaVersion,ProfileID:"retrieval-smoke",Domain:"retrieval",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",RequiredMetrics:[]string{"mrr"},ComparisonGates:map[string]MetricGate{"mrr":{Min:&min}},RepeatedGates:map[string]RepeatedMetricGate{"mrr":{MaxStdDev:&maxStd}}}
	if err:=ValidateEvaluationProfile(profile);err!=nil{t.Fatal(err)}
	record:=RunRecord{Domain:"retrieval",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1"}
	if err:=ValidateProfileForRun(profile,record);err!=nil{t.Fatal(err)}
	snapshot:=MetricSnapshot{Domain:"retrieval",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",Metrics:map[string]MetricValue{"mrr":{Value:.9,Direction:MetricHigherIsBetter,Samples:10}}}
	if err:=ValidateProfileMetrics(profile,snapshot);err!=nil{t.Fatal(err)}
	snapshot.Metrics=map[string]MetricValue{}
	if err:=ValidateProfileMetrics(profile,snapshot);err==nil{t.Fatal("expected required metric validation")}
}

func TestEvaluationProfileRejectsInvalidThresholds(t *testing.T) {
	min,max:=0.9,0.8
	profile:=EvaluationProfile{SchemaVersion:EvaluationProfileSchemaVersion,ProfileID:"bad",Domain:"retrieval",DatasetKind:DatasetKindSynthetic,ComparisonGates:map[string]MetricGate{"mrr":{Min:&min,Max:&max}}}
	if err:=ValidateEvaluationProfile(profile);err==nil{t.Fatal("expected inverted comparison bounds rejection")}
}

func TestLoadEvaluationProfile(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"profile.json")
	data:=[]byte(`{"schema_version":"evaluation-profile-v1","profile_id":"retrieval-v1","domain":"retrieval","dataset_kind":"synthetic","required_metrics":["mrr"],"comparison_gates":{"mrr":{"min":0.8}}}`)
	if err:=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	got,err:=LoadEvaluationProfile(path);if err!=nil{t.Fatal(err)}
	if got.ProfileID!="retrieval-v1"{t.Fatalf("unexpected profile: %+v",got)}
}
