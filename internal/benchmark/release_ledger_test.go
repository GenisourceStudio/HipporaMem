package benchmark

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReleaseDecisionLedgerPublishHistoryAndVerify(t *testing.T) {
	dir:=t.TempDir()
	profilePath:=filepath.Join(dir,"profile.json")
	baselinePath:=filepath.Join(dir,"baseline.json")
	candidatePath:=filepath.Join(dir,"candidate.json")
	for path,data:=range map[string]string{profilePath:"{\"profile\":\"v1\"}",baselinePath:"baseline report",candidatePath:"candidate report"}{
		if err:=os.WriteFile(path,[]byte(data),0o600);err!=nil{t.Fatal(err)}
	}
	baseline:=BaselineRecord{SchemaVersion:BaselineSchemaVersion,BaselineID:"base-v1",Domain:"retrieval",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",RunID:"base-run",ReportSHA256:SHA256([]byte("baseline report")),PromotedAt:time.Date(2026,1,1,0,0,0,0,time.UTC)}
	runs:=[]ReleaseRunEvidence{{RunID:"candidate-1",ReportPath:candidatePath,ReportSHA256:SHA256([]byte("candidate report"))}}
	comparisons:=[]Comparison{{Domain:"retrieval",BaselineRunID:"base-run",CandidateRunID:"candidate-1",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:map[string]MetricDelta{"mrr":{Regression:false}}}}
	repeated:=RepeatedSummary{Domain:"retrieval",RunIDs:[]string{"candidate-1"},DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:map[string]RepeatedMetricSummary{"mrr":{Runs:1,Direction:MetricHigherIsBetter,SamplesPerRun:10}}}
	artifact,err:=NewReleaseArtifact(ReleaseDecision{Status:ReleaseApproved,Comparisons:1,RepeatedRuns:1},baseline,runs,profilePath,SHA256([]byte("{\"profile\":\"v1\"}")),baselinePath,comparisons,repeated,nil,nil)
	if err!=nil{t.Fatal(err)}
	ledger:=filepath.Join(dir,"decisions.jsonl")
	artifactPath:=filepath.Join(dir,"artifacts",artifact.DecisionID+".json")
	record,err:=PublishReleaseArtifact(ledger,artifactPath,artifact)
	if err!=nil{t.Fatal(err)}
	if record.DecisionID!=artifact.DecisionID{t.Fatalf("unexpected decision ID: %+v",record)}
	history,err:=LoadReleaseLedger(ledger);if err!=nil{t.Fatal(err)}
	if len(history)!=1 || history[0].DecisionID!=artifact.DecisionID{t.Fatalf("unexpected history: %+v",history)}
	got,_,err:=VerifyReleaseDecision(ledger,artifact.DecisionID);if err!=nil{t.Fatal(err)}
	if got.Decision.Status!=ReleaseApproved{t.Fatalf("unexpected status: %s",got.Decision.Status)}
	if _,err:=PublishReleaseArtifact(ledger,artifactPath,artifact);err==nil{t.Fatal("expected immutable artifact overwrite to fail")}
}

func TestVerifyReleaseDecisionDetectsProfileTampering(t *testing.T) {
	dir:=t.TempDir()
	profilePath:=filepath.Join(dir,"profile.json")
	baselinePath:=filepath.Join(dir,"baseline.json")
	candidatePath:=filepath.Join(dir,"candidate.json")
	_ = os.WriteFile(profilePath,[]byte("profile-v1"),0o600)
	_ = os.WriteFile(baselinePath,[]byte("baseline"),0o600)
	_ = os.WriteFile(candidatePath,[]byte("candidate"),0o600)
	baseline:=BaselineRecord{SchemaVersion:BaselineSchemaVersion,BaselineID:"base",RunID:"base-run",ReportSHA256:SHA256([]byte("baseline")),PromotedAt:time.Now().UTC()}
	runs:=[]ReleaseRunEvidence{{RunID:"candidate",ReportPath:candidatePath,ReportSHA256:SHA256([]byte("candidate"))}}
	comparisons:=[]Comparison{{Domain:"retrieval",BaselineRunID:"base-run",CandidateRunID:"candidate",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:map[string]MetricDelta{"mrr":{}}}}
	repeated:=RepeatedSummary{Domain:"retrieval",RunIDs:[]string{"candidate"},DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fp",Metrics:map[string]RepeatedMetricSummary{"mrr":{Runs:1}}}
	artifact,err:=NewReleaseArtifact(ReleaseDecision{Status:ReleaseInconclusive},baseline,runs,profilePath,SHA256([]byte("profile-v1")),baselinePath,comparisons,repeated,nil,nil)
	if err!=nil{t.Fatal(err)}
	ledger:=filepath.Join(dir,"ledger.jsonl")
	artifactPath:=filepath.Join(dir,"decision.json")
	if _,err:=PublishReleaseArtifact(ledger,artifactPath,artifact);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(profilePath,[]byte("tampered"),0o600);err!=nil{t.Fatal(err)}
	if _,_,err:=VerifyReleaseDecision(ledger,artifact.DecisionID);err==nil{t.Fatal("expected profile tampering to be detected")}
}
