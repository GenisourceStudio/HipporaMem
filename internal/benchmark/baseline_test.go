package benchmark

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func baselineFixture(t *testing.T, dir string) (string,string) {
	t.Helper()
	report:=filepath.Join(dir,"report.json")
	data:=[]byte(`{"metric":0.9}`)
	if err:=os.WriteFile(report,data,0600);err!=nil{t.Fatal(err)}
	runRegistry:=filepath.Join(dir,"runs.jsonl")
	record:=RunRecord{SchemaVersion:RegistrySchemaVersion,RunID:"run-1",Domain:"retrieval",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fingerprint",RunnerVersion:"test",RecordedAt:time.Now().UTC(),ReportPath:report,ReportSHA256:SHA256(data)}
	if err:=AppendRunRecord(runRegistry,record);err!=nil{t.Fatal(err)}
	return runRegistry,filepath.Join(dir,"baselines.jsonl")
}

func TestPromoteAndVerifyImmutableBaseline(t *testing.T) {
	dir:=t.TempDir()
	runs,baselines:=baselineFixture(t,dir)
	got,err:=PromoteBaseline(runs,baselines,"retrieval-v1","run-1")
	if err!=nil{t.Fatal(err)}
	if got.BaselineID!="retrieval-v1" || got.RunID!="run-1"{t.Fatalf("unexpected baseline: %+v",got)}
	verified,err:=VerifyBaseline(runs,baselines,"retrieval-v1")
	if err!=nil{t.Fatal(err)}
	if verified.ReportSHA256!=got.ReportSHA256{t.Fatal("verified digest differs")}
	if _,err:=PromoteBaseline(runs,baselines,"retrieval-v1","run-1");err==nil{t.Fatal("expected immutable ID rejection")}
}

func TestBaselineVerificationDetectsArtifactMutation(t *testing.T) {
	dir:=t.TempDir()
	runs,baselines:=baselineFixture(t,dir)
	if _,err:=PromoteBaseline(runs,baselines,"baseline-a","run-1");err!=nil{t.Fatal(err)}
	run,err:=FindRun(runs,"run-1");if err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(run.ReportPath,[]byte("tampered"),0600);err!=nil{t.Fatal(err)}
	if _,err:=VerifyBaseline(runs,baselines,"baseline-a");err==nil{t.Fatal("expected artifact digest failure")}
}

func TestLoadBaselinesRejectsDuplicateIDs(t *testing.T) {
	dir:=t.TempDir()
	path:=filepath.Join(dir,"baselines.jsonl")
	line:=`{"schema_version":"benchmark-baseline-v1","baseline_id":"b","domain":"retrieval","dataset_kind":"synthetic","dataset_version":"v1","dataset_fingerprint":"fp","run_id":"r","report_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","promoted_at":"2026-01-01T00:00:00Z"}`
	if err:=os.WriteFile(path,[]byte(line+"\n"+line+"\n"),0600);err!=nil{t.Fatal(err)}
	if _,err:=LoadBaselines(path);err==nil{t.Fatal("expected duplicate baseline ID rejection")}
}
