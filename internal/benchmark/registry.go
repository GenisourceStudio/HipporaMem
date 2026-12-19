// Package benchmark contains domain-neutral benchmark metadata and registry
// primitives shared by evaluation domains.
package benchmark

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const RegistrySchemaVersion = "benchmark-registry-v1"

type RunRecord struct {
	SchemaVersion string `json:"schema_version"`
	RunID string `json:"run_id"`
	Domain string `json:"domain"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	RunnerVersion string `json:"runner_version"`
	RecordedAt time.Time `json:"recorded_at"`
	ReportPath string `json:"report_path"`
	ReportSHA256 string `json:"report_sha256"`
}

func ValidateRunRecord(record RunRecord) error {
	if record.SchemaVersion != RegistrySchemaVersion { return fmt.Errorf("unsupported registry schema version %q", record.SchemaVersion) }
	if strings.TrimSpace(record.RunID)=="" { return errors.New("run ID is required") }
	if strings.TrimSpace(record.Domain)=="" { return errors.New("evaluation domain is required") }
	if err:=ValidateDatasetKind(record.DatasetKind);err!=nil{return err}
	if strings.TrimSpace(record.DatasetVersion)=="" || strings.TrimSpace(record.DatasetFingerprint)=="" { return errors.New("dataset version and fingerprint are required") }
	if strings.TrimSpace(record.RunnerVersion)=="" { return errors.New("runner version is required") }
	if record.RecordedAt.IsZero() { return errors.New("recorded timestamp is required") }
	if strings.TrimSpace(record.ReportPath)=="" || strings.TrimSpace(record.ReportSHA256)=="" { return errors.New("report path and SHA-256 are required") }
	if len(record.ReportSHA256)!=64 { return errors.New("report SHA-256 must be a 64-character hex digest") }
	if _,err:=hex.DecodeString(record.ReportSHA256);err!=nil{return fmt.Errorf("invalid report SHA-256: %w",err)}
	return nil
}

// LoadRegistry reads newline-delimited, append-only run records and rejects
// duplicate run IDs or malformed provenance.
func LoadRegistry(path string) ([]RunRecord,error) {
	f,err:=os.Open(path)
	if err!=nil{return nil,fmt.Errorf("open benchmark registry: %w",err)}
	defer f.Close()
	scanner:=bufio.NewScanner(f)
	scanner.Buffer(make([]byte,4096),4*1024*1024)
	var records []RunRecord
	seen:=map[string]bool{}
	for line:=1;scanner.Scan();line++{
		raw:=strings.TrimSpace(scanner.Text())
		if raw==""{continue}
		var record RunRecord
		if err:=json.Unmarshal([]byte(raw),&record);err!=nil{return nil,fmt.Errorf("decode registry line %d: %w",line,err)}
		if err:=ValidateRunRecord(record);err!=nil{return nil,fmt.Errorf("registry line %d: %w",line,err)}
		if seen[record.RunID]{return nil,fmt.Errorf("duplicate run ID %q in benchmark registry",record.RunID)}
		seen[record.RunID]=true
		records=append(records,record)
	}
	if err:=scanner.Err();err!=nil{return nil,err}
	return records,nil
}

// AppendRunRecord verifies the report artifact before appending a record. It
// refuses duplicate IDs and never modifies existing registry lines.
func AppendRunRecord(registryPath string, record RunRecord) error {
	if err:=ValidateRunRecord(record);err!=nil{return err}
	if _,err:=os.Stat(record.ReportPath);err!=nil{return fmt.Errorf("stat report artifact: %w",err)}
	data,err:=os.ReadFile(record.ReportPath)
	if err!=nil{return fmt.Errorf("read report artifact: %w",err)}
	if SHA256(data)!=record.ReportSHA256{return errors.New("report artifact SHA-256 does not match registry record")}
	if err:=os.MkdirAll(filepath.Dir(registryPath),0o755);err!=nil{return fmt.Errorf("create registry directory: %w",err)}
	if _,err:=os.Stat(registryPath);err==nil{
		records,err:=LoadRegistry(registryPath)
		if err!=nil{return err}
		for _,existing:=range records{if existing.RunID==record.RunID{return fmt.Errorf("run ID %q already exists in benchmark registry",record.RunID)}}
	}else if !os.IsNotExist(err){return err}
	encoded,err:=json.Marshal(record)
	if err!=nil{return err}
	file,err:=os.OpenFile(registryPath,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0o644)
	if err!=nil{return fmt.Errorf("open benchmark registry for append: %w",err)}
	defer file.Close()
	if _,err:=file.Write(append(encoded,'\n'));err!=nil{return err}
	return file.Sync()
}

func VerifyReportArtifact(record RunRecord) error {
	if err:=ValidateRunRecord(record);err!=nil{return err}
	data,err:=os.ReadFile(record.ReportPath)
	if err!=nil{return err}
	if SHA256(data)!=record.ReportSHA256{return fmt.Errorf("report SHA-256 mismatch for run %q",record.RunID)}
	return nil
}

func SHA256(data []byte) string {
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
