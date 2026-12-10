package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/benchmark"
)

func writeRun(t *testing.T, registry, dir, id string, score float64) {
	t.Helper()
	report:=map[string]any{"dataset_kind":"synthetic","dataset_fingerprint":"fp","experiment":map[string]any{"dataset_version":"v1"},"overall":map[string]any{"total":10,"action_accuracy":score,"target_selection_accuracy":score,"survivor_samples":0,"mutation_false_positives":0,"mutation_false_negatives":0,"confidence_brier_score":.1,"confidence_ece":.1,"calibration_samples":10}}
	data,err:=json.Marshal(report);if err!=nil{t.Fatal(err)}
	path:=filepath.Join(dir,id+".json")
	if err:=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	entry:=benchmark.RunRecord{SchemaVersion:benchmark.RegistrySchemaVersion,RunID:id,Domain:"consolidation",DatasetKind:benchmark.DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",RunnerVersion:"v1",RecordedAt:time.Now().UTC(),ReportPath:path,ReportSHA256:benchmark.SHA256(data)}
	if err:=benchmark.AppendRunRecord(registry,entry);err!=nil{t.Fatal(err)}
}

func TestCompareRegisteredRunsAndArtifactVerification(t *testing.T) {
	dir:=t.TempDir();registry:=filepath.Join(dir,"registry.jsonl")
	writeRun(t,registry,dir,"base",.9);writeRun(t,registry,dir,"candidate",.8)
	got,err:=compareRegisteredRuns(registry,"base","candidate","","")
	if err!=nil{t.Fatal(err)}
	if !got.Comparison.Metrics["action_accuracy"].Regression{t.Fatalf("expected regression: %+v",got)}
	if _,err:=compareRegisteredRuns(registry,"base","candidate",filepath.Join(dir,"missing.json"),"");err==nil{t.Fatal("expected missing gates file error")}
}

func TestCompareRegisteredRunsWithEvaluationProfile(t *testing.T) {
	dir:=t.TempDir();registry:=filepath.Join(dir,"registry.jsonl")
	writeRun(t,registry,dir,"base",.9);writeRun(t,registry,dir,"candidate",.8)
	profile:=filepath.Join(dir,"profile.json")
	data:=[]byte(`{"schema_version":"evaluation-profile-v1","profile_id":"consolidation-smoke","domain":"consolidation","dataset_kind":"synthetic","dataset_version":"v1","required_metrics":["action_accuracy"],"comparison_gates":{"action_accuracy":{"min":0.7}}}`)
	if err:=os.WriteFile(profile,data,0600);err!=nil{t.Fatal(err)}
	got,err:=compareRegisteredRuns(registry,"base","candidate","",profile)
	if err!=nil{t.Fatal(err)}
	if got.QualityGatePassed==nil || !*got.QualityGatePassed{t.Fatalf("expected profile gate pass: %+v",got)}
	if _,err:=compareRegisteredRuns(registry,"base","candidate",filepath.Join(dir,"gates.json"),profile);err==nil{t.Fatal("expected explicit gates/profile conflict")}
}
