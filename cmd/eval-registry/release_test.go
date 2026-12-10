package main

import (
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/benchmark"
)

func TestReleaseRegisteredRunsApproved(t *testing.T) {
	dir:=t.TempDir();registry:=filepath.Join(dir,"runs.jsonl");baselines:=filepath.Join(dir,"baselines.jsonl")
	writeRun(t,registry,dir,"baseline-run",.8)
	for _,run:=range []struct{id string;score float64}{{"candidate-a",.86},{"candidate-b",.87},{"candidate-c",.85}} { writeRun(t,registry,dir,run.id,run.score) }
	if _,err:=benchmark.PromoteBaseline(registry,baselines,"trusted-baseline","baseline-run");err!=nil{t.Fatal(err)}
	profile:=filepath.Join(dir,"profile.json")
	data:=[]byte(`{
		"schema_version":"evaluation-profile-v1",
		"profile_id":"consolidation-release",
		"domain":"consolidation",
		"dataset_kind":"synthetic",
		"dataset_version":"v1",
		"required_metrics":["action_accuracy"],
		"comparison_gates":{"action_accuracy":{"min":0.7}},
		"repeated_gates":{"action_accuracy":{"max_std_dev":0.2}},
		"release_policy":{
			"min_repeated_runs":3,
			"min_samples_per_run":5,
			"reject_on_regression":true,
			"confidence_gates":{"action_accuracy":{"min":0.7}}
		}
	}`)
	if err:=os.WriteFile(profile,data,0600);err!=nil{t.Fatal(err)}
	got,err:=releaseRegisteredRuns(registry,baselines,"trusted-baseline","candidate-a,candidate-b,candidate-c",profile)
	if err!=nil{t.Fatal(err)}
	if got.Decision.Status!=benchmark.ReleaseApproved{t.Fatalf("expected approved, got %+v",got)}
}

func TestReleaseRegisteredRunsRejectsRegression(t *testing.T) {
	dir:=t.TempDir();registry:=filepath.Join(dir,"runs.jsonl");baselines:=filepath.Join(dir,"baselines.jsonl")
	writeRun(t,registry,dir,"baseline-run",.9)
	writeRun(t,registry,dir,"candidate-a",.6)
	writeRun(t,registry,dir,"candidate-b",.62)
	if _,err:=benchmark.PromoteBaseline(registry,baselines,"trusted-baseline","baseline-run");err!=nil{t.Fatal(err)}
	profile:=filepath.Join(dir,"profile.json")
	data:=[]byte(`{
		"schema_version":"evaluation-profile-v1",
		"profile_id":"consolidation-release",
		"domain":"consolidation",
		"dataset_kind":"synthetic",
		"dataset_version":"v1",
		"required_metrics":["action_accuracy"],
		"release_policy":{"min_repeated_runs":2,"reject_on_regression":true}
	}`)
	if err:=os.WriteFile(profile,data,0600);err!=nil{t.Fatal(err)}
	got,err:=releaseRegisteredRuns(registry,baselines,"trusted-baseline","candidate-a,candidate-b",profile)
	if err!=nil{t.Fatal(err)}
	if got.Decision.Status!=benchmark.ReleaseRejected{t.Fatalf("expected rejected, got %+v",got)}
}


func TestReproduceRegisteredReleaseIdenticalAndTamperedEvidence(t *testing.T) {
	dir:=t.TempDir()
	registry:=filepath.Join(dir,"runs.jsonl")
	baselines:=filepath.Join(dir,"baselines.jsonl")
	ledger:=filepath.Join(dir,"decisions.jsonl")
	writeRun(t,registry,dir,"baseline-run",.8)
	for _,run:=range []struct{id string;score float64}{{"candidate-a",.86},{"candidate-b",.87},{"candidate-c",.85}} {
		writeRun(t,registry,dir,run.id,run.score)
	}
	if _,err:=benchmark.PromoteBaseline(registry,baselines,"trusted-baseline","baseline-run");err!=nil { t.Fatal(err) }
	profile:=filepath.Join(dir,"profile.json")
	data:=[]byte(`{
		"schema_version":"evaluation-profile-v1",
		"profile_id":"consolidation-release",
		"domain":"consolidation",
		"dataset_kind":"synthetic",
		"dataset_version":"v1",
		"required_metrics":["action_accuracy"],
		"comparison_gates":{"action_accuracy":{"min":0.7}},
		"repeated_gates":{"action_accuracy":{"max_std_dev":0.2}},
		"release_policy":{"min_repeated_runs":3,"min_samples_per_run":5,"reject_on_regression":true,"confidence_gates":{"action_accuracy":{"min":0.7}}}
	}`)
	if err:=os.WriteFile(profile,data,0600);err!=nil { t.Fatal(err) }
	artifact,err:=releaseRegisteredRuns(registry,baselines,"trusted-baseline","candidate-a,candidate-b,candidate-c",profile)
	if err!=nil { t.Fatal(err) }
	artifactPath:=filepath.Join(dir,"release.json")
	if _,err:=benchmark.PublishReleaseArtifact(ledger,artifactPath,artifact);err!=nil { t.Fatal(err) }

	report,err:=reproduceRegisteredRelease(registry,baselines,ledger,artifact.DecisionID)
	if err!=nil { t.Fatal(err) }
	if report.Status!=benchmark.ReproductionIdentical { t.Fatalf("expected identical replay, got %+v",report) }

	runRecord,err:=benchmark.FindRun(registry,"candidate-a")
	if err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(runRecord.ReportPath,[]byte("tampered report"),0600);err!=nil { t.Fatal(err) }
	report,err=reproduceRegisteredRelease(registry,baselines,ledger,artifact.DecisionID)
	if err!=nil { t.Fatal(err) }
	if report.Status!=benchmark.ReproductionNotReproducible { t.Fatalf("expected non-reproducible result, got %+v",report) }
}
