package benchmark

import (
	"os"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func testRecord(t *testing.T, reportPath string, report []byte) RunRecord {
	t.Helper()
	if err:=os.WriteFile(reportPath,report,0o600);err!=nil{t.Fatal(err)}
	return RunRecord{
		SchemaVersion:RegistrySchemaVersion,RunID:"retrieval-run-001",Domain:"retrieval",
		DatasetKind:DatasetKindSynthetic,DatasetVersion:"retrieval-v1",
		DatasetFingerprint:"dataset-fingerprint",RunnerVersion:"runner-v1",
		RecordedAt:time.Date(2026,12,11,0,0,0,0,time.UTC),ReportPath:reportPath,
		ReportSHA256:SHA256(report),
	}
}

func TestAppendAndLoadRegistryAcrossEvaluationDomains(t *testing.T) {
	dir:=t.TempDir()
	retrievalReport:=[]byte(`{"domain":"retrieval","metrics":{"mrr":0.75}}`)
	consolidationReport:=[]byte(`{"domain":"consolidation","metrics":{"action_accuracy":0.9}}`)
	retrieval:=testRecord(t,filepath.Join(dir,"retrieval.json"),retrievalReport)
	consolidation:=testRecord(t,filepath.Join(dir,"consolidation.json"),consolidationReport)
	consolidation.RunID="consolidation-run-001"
	consolidation.Domain="consolidation"
	consolidation.DatasetKind=DatasetKindHumanCurated
	registry:=filepath.Join(dir,"registry","runs.jsonl")
	if err:=AppendRunRecord(registry,retrieval);err!=nil{t.Fatal(err)}
	if err:=AppendRunRecord(registry,consolidation);err!=nil{t.Fatal(err)}
	records,err:=LoadRegistry(registry)
	if err!=nil{t.Fatal(err)}
	if len(records)!=2 || records[0].Domain!="retrieval" || records[1].Domain!="consolidation" || records[1].DatasetKind!=DatasetKindHumanCurated {
		t.Fatalf("unexpected cross-domain registry records: %+v",records)
	}
	if err:=VerifyReportArtifact(records[0]);err!=nil{t.Fatalf("verify report: %v",err)}
}

func TestAppendRegistryRejectsDuplicateRunIDAndModifiedArtifact(t *testing.T) {
	dir:=t.TempDir()
	report:=[]byte(`{"result":"original"}`)
	record:=testRecord(t,filepath.Join(dir,"report.json"),report)
	registry:=filepath.Join(dir,"runs.jsonl")
	if err:=AppendRunRecord(registry,record);err!=nil{t.Fatal(err)}
	if err:=AppendRunRecord(registry,record);err==nil{t.Fatal("expected duplicate run ID rejection")}
	if err:=os.WriteFile(record.ReportPath,[]byte(`{"result":"tampered"}`),0o600);err!=nil{t.Fatal(err)}
	if err:=VerifyReportArtifact(record);err==nil{t.Fatal("expected report integrity failure")}
}

func TestLoadRegistryRejectsDuplicateIDsAndInvalidProvenance(t *testing.T) {
	dir:=t.TempDir()
	report:=[]byte("{}")
	record:=testRecord(t,filepath.Join(dir,"report.json"),report)
	encoded,err:=json.Marshal(record)
	if err!=nil{t.Fatal(err)}
	path:=filepath.Join(dir,"duplicate.jsonl")
	if err:=os.WriteFile(path,append(append(append([]byte{},encoded...), '\n'),append(encoded,'\n')...),0o600);err!=nil{t.Fatal(err)}
	if _,err:=LoadRegistry(path);err==nil{t.Fatal("expected duplicate ID rejection")}
	record.DatasetKind="unknown"
	if err:=ValidateRunRecord(record);err==nil{t.Fatal("expected invalid dataset kind rejection")}
}
