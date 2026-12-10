package benchmark

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArchiveReproductionHistoryAndVerify(t *testing.T) {
	dir:=t.TempDir()
	reportPath:=filepath.Join(dir,"source-report.json")
	historyPath:=filepath.Join(dir,"history.jsonl")
	report:=NewReproductionReport("decision-archive",nil,nil,os.ErrNotExist)
	if err:=WriteReproductionReport(reportPath,report);err!=nil{t.Fatal(err)}
	record,err:=NewReproductionHistoryRecord(reportPath,report,time.Date(2026,12,11,1,2,3,0,time.UTC));if err!=nil{t.Fatal(err)}
	if err:=AppendReproductionHistory(historyPath,record);err!=nil{t.Fatal(err)}
	archiveDir:=filepath.Join(dir,"archive")
	first,err:=ArchiveReproductionHistory(historyPath,archiveDir);if err!=nil{t.Fatal(err)}
	if first.Total!=1||first.Archived!=1||first.AlreadyArchived!=0{t.Fatalf("unexpected first archive result: %+v",first)}
	second,err:=ArchiveReproductionHistory(historyPath,archiveDir);if err!=nil{t.Fatal(err)}
	if second.Total!=1||second.Archived!=0||second.AlreadyArchived!=1{t.Fatalf("archive should be idempotent: %+v",second)}
	verified,err:=VerifyReproductionArchive(archiveDir);if err!=nil{t.Fatal(err)}
	if verified.Total!=1||verified.Verified!=1||verified.Failed!=0{t.Fatalf("unexpected archive verification: %+v",verified)}
	snapshotPath:=filepath.Join(archiveDir,"snapshots",first.SnapshotID+".json")
	snapshotBytes,err:=os.ReadFile(snapshotPath);if err!=nil{t.Fatal(err)}
	var snapshot ReproductionArchiveSnapshot
	if err:=json.Unmarshal(snapshotBytes,&snapshot);err!=nil{t.Fatal(err)}
	registryBytes,err:=os.ReadFile(historyPath);if err!=nil{t.Fatal(err)}
	if snapshot.SchemaVersion!=ReproductionArchiveSnapshotSchemaVersion||snapshot.SourceRegistrySHA256!=SHA256(registryBytes)||len(snapshot.IncludedReproductionIDs)!=1||snapshot.IncludedReproductionIDs[0]!=record.ReproductionID{t.Fatalf("unexpected archive snapshot: %+v",snapshot)}
	if _,err:=os.Stat(reportPath);err!=nil{t.Fatalf("source report must remain in place: %v",err)}
}

func TestVerifyReproductionArchiveDetectsTampering(t *testing.T) {
	dir:=t.TempDir()
	reportPath:=filepath.Join(dir,"source-report.json")
	historyPath:=filepath.Join(dir,"history.jsonl")
	report:=NewReproductionReport("decision-tamper",nil,nil,os.ErrNotExist)
	if err:=WriteReproductionReport(reportPath,report);err!=nil{t.Fatal(err)}
	record,err:=NewReproductionHistoryRecord(reportPath,report,time.Now().UTC());if err!=nil{t.Fatal(err)}
	if err:=AppendReproductionHistory(historyPath,record);err!=nil{t.Fatal(err)}
	archiveDir:=filepath.Join(dir,"archive")
	if _,err:=ArchiveReproductionHistory(historyPath,archiveDir);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(archiveDir,record.ReproductionID+".json"),[]byte("{}"),0600);err!=nil{t.Fatal(err)}
	result,err:=VerifyReproductionArchive(archiveDir);if err!=nil{t.Fatal(err)}
	if result.Total!=1||result.Verified!=0||result.Failed!=1{t.Fatalf("expected archive tampering failure: %+v",result)}
}

func TestArchiveReproductionHistoryRejectsInvalidSourceEvidence(t *testing.T) {
	dir:=t.TempDir()
	reportPath:=filepath.Join(dir,"report.json")
	historyPath:=filepath.Join(dir,"history.jsonl")
	report:=NewReproductionReport("decision-invalid",nil,nil,os.ErrNotExist)
	if err:=WriteReproductionReport(reportPath,report);err!=nil{t.Fatal(err)}
	record,err:=NewReproductionHistoryRecord(reportPath,report,time.Now().UTC());if err!=nil{t.Fatal(err)}
	if err:=AppendReproductionHistory(historyPath,record);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(reportPath,[]byte("{}"),0600);err!=nil{t.Fatal(err)}
	if _,err:=ArchiveReproductionHistory(historyPath,filepath.Join(dir,"archive"));err==nil{t.Fatal("expected invalid source evidence to block archive")}
}
