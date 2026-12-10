package benchmark

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const BaselineSchemaVersion = "benchmark-baseline-v1"

type BaselineRecord struct {
	SchemaVersion string `json:"schema_version"`
	BaselineID string `json:"baseline_id"`
	Domain string `json:"domain"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	RunID string `json:"run_id"`
	ReportSHA256 string `json:"report_sha256"`
	PromotedAt time.Time `json:"promoted_at"`
}

// LoadBaselines reads the append-only baseline ledger and rejects malformed
// records or duplicate baseline IDs.
func LoadBaselines(path string) ([]BaselineRecord,error) {
	f,err:=os.Open(path)
	if err!=nil { return nil,fmt.Errorf("open baseline registry: %w",err) }
	defer f.Close()
	scanner:=bufio.NewScanner(f)
	scanner.Buffer(make([]byte,4096),4*1024*1024)
	var records []BaselineRecord
	seen:=map[string]bool{}
	for line:=1;scanner.Scan();line++ {
		raw:=strings.TrimSpace(scanner.Text())
		if raw=="" { continue }
		var record BaselineRecord
		if err:=json.Unmarshal([]byte(raw),&record);err!=nil { return nil,fmt.Errorf("decode baseline line %d: %w",line,err) }
		if err:=validateBaseline(record);err!=nil { return nil,fmt.Errorf("baseline line %d: %w",line,err) }
		if seen[record.BaselineID] { return nil,fmt.Errorf("duplicate baseline ID %q",record.BaselineID) }
		seen[record.BaselineID]=true
		records=append(records,record)
	}
	if err:=scanner.Err();err!=nil { return nil,err }
	return records,nil
}

func validateBaseline(record BaselineRecord) error {
	if record.SchemaVersion!=BaselineSchemaVersion { return fmt.Errorf("unsupported baseline schema version %q",record.SchemaVersion) }
	if strings.TrimSpace(record.BaselineID)=="" || strings.TrimSpace(record.Domain)=="" || strings.TrimSpace(record.RunID)=="" { return fmt.Errorf("baseline ID, domain, and run ID are required") }
	if err:=ValidateDatasetKind(record.DatasetKind);err!=nil{return err}
	if strings.TrimSpace(record.DatasetVersion)=="" || strings.TrimSpace(record.DatasetFingerprint)=="" { return fmt.Errorf("baseline dataset provenance is required") }
	if len(record.ReportSHA256)!=64 { return fmt.Errorf("baseline report SHA-256 must contain 64 hex characters") }
	if record.PromotedAt.IsZero() { return fmt.Errorf("baseline promotion timestamp is required") }
	return nil
}

// PromoteBaseline creates an immutable baseline pointer to an existing,
// artifact-verified run. Existing baseline IDs can never be overwritten.
func PromoteBaseline(runRegistryPath, baselineRegistryPath, baselineID, runID string) (BaselineRecord,error) {
	if strings.TrimSpace(baselineID)=="" || strings.TrimSpace(runID)=="" { return BaselineRecord{},fmt.Errorf("baseline ID and run ID are required") }
	run,err:=FindRun(runRegistryPath,runID)
	if err!=nil{return BaselineRecord{},err}
	if err:=VerifyReportArtifact(run);err!=nil{return BaselineRecord{},fmt.Errorf("verify candidate run artifact: %w",err)}
	if _,err:=os.Stat(baselineRegistryPath);err==nil {
		records,err:=LoadBaselines(baselineRegistryPath);if err!=nil{return BaselineRecord{},err}
		for _,existing:=range records { if existing.BaselineID==baselineID { return BaselineRecord{},fmt.Errorf("baseline ID %q already exists and is immutable",baselineID) } }
	} else if !os.IsNotExist(err) { return BaselineRecord{},err }
	record:=BaselineRecord{SchemaVersion:BaselineSchemaVersion,BaselineID:baselineID,Domain:run.Domain,DatasetKind:run.DatasetKind,DatasetVersion:run.DatasetVersion,DatasetFingerprint:run.DatasetFingerprint,RunID:run.RunID,ReportSHA256:run.ReportSHA256,PromotedAt:time.Now().UTC()}
	if err:=validateBaseline(record);err!=nil{return BaselineRecord{},err}
	if err:=os.MkdirAll(filepath.Dir(baselineRegistryPath),0o755);err!=nil{return BaselineRecord{},err}
	data,err:=json.Marshal(record);if err!=nil{return BaselineRecord{},err}
	f,err:=os.OpenFile(baselineRegistryPath,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0o644);if err!=nil{return BaselineRecord{},err}
	defer f.Close()
	if _,err:=f.Write(append(data,'\n'));err!=nil{return BaselineRecord{},err}
	if err:=f.Sync();err!=nil{return BaselineRecord{},err}
	return record,nil
}

func FindBaseline(path,baselineID string) (BaselineRecord,error) {
	if strings.TrimSpace(baselineID)=="" { return BaselineRecord{},fmt.Errorf("baseline ID is required") }
	records,err:=LoadBaselines(path);if err!=nil{return BaselineRecord{},err}
	for _,record:=range records { if record.BaselineID==baselineID{return record,nil} }
	return BaselineRecord{},fmt.Errorf("baseline ID %q not found",baselineID)
}

// VerifyBaseline checks that the referenced run still exists and its immutable
// report digest and dataset provenance agree with the promoted baseline.
func VerifyBaseline(runRegistryPath,baselineRegistryPath,baselineID string) (BaselineRecord,error) {
	baseline,err:=FindBaseline(baselineRegistryPath,baselineID);if err!=nil{return BaselineRecord{},err}
	run,err:=FindRun(runRegistryPath,baseline.RunID);if err!=nil{return BaselineRecord{},fmt.Errorf("resolve baseline run: %w",err)}
	if run.Domain!=baseline.Domain || run.DatasetKind!=baseline.DatasetKind || run.DatasetVersion!=baseline.DatasetVersion || run.DatasetFingerprint!=baseline.DatasetFingerprint || run.ReportSHA256!=baseline.ReportSHA256 {
		return BaselineRecord{},fmt.Errorf("baseline %q no longer matches its source run provenance",baselineID)
	}
	if err:=VerifyReportArtifact(run);err!=nil{return BaselineRecord{},fmt.Errorf("verify baseline artifact: %w",err)}
	return baseline,nil
}
