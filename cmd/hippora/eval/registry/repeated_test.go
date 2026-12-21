package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/benchmark"
)

func writeRepeatedRun(t *testing.T, registry, dir, id string, score float64) {
	t.Helper()
	report:=map[string]any{
		"dataset_kind":"synthetic","dataset_fingerprint":"stable-fingerprint",
		"experiment":map[string]any{"dataset_version":"v1"},
		"overall":map[string]any{
			"total":10,"action_accuracy":score,"target_selection_accuracy":score,
			"survivor_samples":0,"mutation_false_positives":0,"mutation_false_negatives":0,
			"confidence_brier_score":.1,"confidence_ece":.1,"calibration_samples":10,
		},
	}
	data,err:=json.Marshal(report)
	if err!=nil { t.Fatal(err) }
	path:=filepath.Join(dir,id+".json")
	if err:=os.WriteFile(path,data,0600);err!=nil { t.Fatal(err) }
	record:=benchmark.RunRecord{
		SchemaVersion:benchmark.RegistrySchemaVersion,RunID:id,Domain:"consolidation",
		DatasetKind:benchmark.DatasetKindSynthetic,DatasetVersion:"v1",
		DatasetFingerprint:"stable-fingerprint",RunnerVersion:"fixture-v1",
		RecordedAt:time.Now().UTC(),ReportPath:path,ReportSHA256:benchmark.SHA256(data),
	}
	if err:=benchmark.AppendRunRecord(registry,record);err!=nil { t.Fatal(err) }
}

func TestSummarizeRegisteredRuns(t *testing.T) {
	dir:=t.TempDir()
	registry:=filepath.Join(dir,"registry.jsonl")
	writeRepeatedRun(t,registry,dir,"run-a",.8)
	writeRepeatedRun(t,registry,dir,"run-b",.9)
	writeRepeatedRun(t,registry,dir,"run-c",.7)
	got,err:=summarizeRegisteredRuns(registry,"run-a, run-b,run-c","","")
	if err!=nil { t.Fatal(err) }
	if got.Summary.Domain!="consolidation" || len(got.Summary.RunIDs)!=3 || got.Summary.Metrics["action_accuracy"].Runs!=3 {
		t.Fatalf("unexpected summary: %+v",got)
	}
}

func TestSummarizeRegisteredRunsGatesAndValidation(t *testing.T) {
	dir:=t.TempDir()
	registry:=filepath.Join(dir,"registry.jsonl")
	writeRepeatedRun(t,registry,dir,"run-a",.8)
	writeRepeatedRun(t,registry,dir,"run-b",.9)
	gates:=filepath.Join(dir,"gates.json")
	if err:=os.WriteFile(gates,[]byte(`{"action_accuracy":{"min_mean":0.95}}`),0600);err!=nil { t.Fatal(err) }
	got,err:=summarizeRegisteredRuns(registry,"run-a,run-b",gates,"")
	if err!=nil { t.Fatal(err) }
	if got.QualityGatePassed==nil || *got.QualityGatePassed || len(got.GateFailures)!=1 { t.Fatalf("expected failed quality gate: %+v",got) }
	if _,err:=summarizeRegisteredRuns(registry,"run-a,run-a","","");err==nil { t.Fatal("expected duplicate run ID error") }
	if _,err:=summarizeRegisteredRuns(registry,"run-a","","");err==nil { t.Fatal("expected minimum run count error") }
}

func TestSummarizeRegisteredRunsWithEvaluationProfile(t *testing.T) {
	dir:=t.TempDir();registry:=filepath.Join(dir,"registry.jsonl")
	writeRepeatedRun(t,registry,dir,"run-a",.8);writeRepeatedRun(t,registry,dir,"run-b",.9)
	profile:=filepath.Join(dir,"profile.json")
	data:=[]byte(`{"schema_version":"evaluation-profile-v1","profile_id":"consolidation-stability","domain":"consolidation","dataset_kind":"synthetic","dataset_version":"v1","required_metrics":["action_accuracy"],"repeated_gates":{"action_accuracy":{"min_mean":0.95,"max_std_dev":1.0}}}`)
	if err:=os.WriteFile(profile,data,0600);err!=nil{t.Fatal(err)}
	got,err:=summarizeRegisteredRuns(registry,"run-a,run-b","",profile)
	if err!=nil{t.Fatal(err)}
	if got.QualityGatePassed==nil || *got.QualityGatePassed || len(got.GateFailures)!=1{t.Fatalf("expected profile stability gate failure: %+v",got)}
}
