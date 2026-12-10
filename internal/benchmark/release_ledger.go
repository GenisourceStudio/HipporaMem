package benchmark

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	ReleaseArtifactSchemaVersion = "release-decision-artifact-v1"
	ReleaseLedgerSchemaVersion = "release-decision-ledger-v1"
)

type ReleaseRunEvidence struct {
	RunID string `json:"run_id"`
	ReportPath string `json:"report_path"`
	ReportSHA256 string `json:"report_sha256"`
}

type ReleaseArtifact struct {
	SchemaVersion string `json:"schema_version"`
	DecisionID string `json:"decision_id"`
	Decision ReleaseDecision `json:"decision"`
	Baseline BaselineRecord `json:"baseline"`
	BaselineReportPath string `json:"baseline_report_path"`
	Runs []ReleaseRunEvidence `json:"runs"`
	ProfilePath string `json:"profile_path"`
	ProfileSHA256 string `json:"profile_sha256"`
	Comparisons []Comparison `json:"comparisons"`
	Repeated RepeatedSummary `json:"repeated_summary"`
	ComparisonFailures []GateFailure `json:"comparison_gate_failures,omitempty"`
	RepeatedFailures []RepeatedGateFailure `json:"repeated_gate_failures,omitempty"`
}

type ReleaseLedgerRecord struct {
	SchemaVersion string `json:"schema_version"`
	DecisionID string `json:"decision_id"`
	Status ReleaseStatus `json:"status"`
	ArtifactPath string `json:"artifact_path"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	RecordedAt time.Time `json:"recorded_at"`
}

func NewReleaseArtifact(decision ReleaseDecision, baseline BaselineRecord, runs []ReleaseRunEvidence, profilePath, profileSHA, baselineReportPath string, comparisons []Comparison, repeated RepeatedSummary, comparisonFailures []GateFailure, repeatedFailures []RepeatedGateFailure) (ReleaseArtifact,error) {
	if decision.Status!=ReleaseApproved && decision.Status!=ReleaseRejected && decision.Status!=ReleaseInconclusive { return ReleaseArtifact{},fmt.Errorf("invalid release decision status %q",decision.Status) }
	if baseline.BaselineID=="" || baseline.RunID=="" { return ReleaseArtifact{},fmt.Errorf("baseline identity is required") }
	if strings.TrimSpace(profilePath)=="" || len(profileSHA)!=64 || strings.TrimSpace(baselineReportPath)=="" { return ReleaseArtifact{},fmt.Errorf("profile path, SHA-256, and baseline report path are required") }
	if len(runs)==0 || len(runs)!=len(comparisons) { return ReleaseArtifact{},fmt.Errorf("run evidence and comparison counts must be equal and non-zero") }
	copyRuns:=append([]ReleaseRunEvidence(nil),runs...)
	sort.Slice(copyRuns,func(i,j int)bool{return copyRuns[i].RunID<copyRuns[j].RunID})
	for i,run:=range copyRuns {
		if run.RunID=="" || run.ReportPath=="" || len(run.ReportSHA256)!=64 { return ReleaseArtifact{},fmt.Errorf("run evidence %d is incomplete",i) }
		if i>0 && copyRuns[i-1].RunID==run.RunID { return ReleaseArtifact{},fmt.Errorf("duplicate run evidence %q",run.RunID) }
	}
	a:=ReleaseArtifact{SchemaVersion:ReleaseArtifactSchemaVersion,Decision:decision,Baseline:baseline,BaselineReportPath:baselineReportPath,Runs:copyRuns,ProfilePath:profilePath,ProfileSHA256:profileSHA,Comparisons:comparisons,Repeated:repeated,ComparisonFailures:comparisonFailures,RepeatedFailures:repeatedFailures}
	id,err:=releaseDecisionID(a);if err!=nil{return ReleaseArtifact{},err};a.DecisionID=id
	return a,nil
}

func releaseDecisionID(artifact ReleaseArtifact)(string,error){
	artifact.DecisionID=""
	data,err:=json.Marshal(artifact);if err!=nil{return "",err}
	return SHA256(data),nil
}

// PublishReleaseArtifact writes a content-addressed decision artifact without
// overwriting existing files, then appends its digest to the immutable ledger.
func PublishReleaseArtifact(ledgerPath, artifactPath string, artifact ReleaseArtifact)(ReleaseLedgerRecord,error){
	if artifact.SchemaVersion!=ReleaseArtifactSchemaVersion{return ReleaseLedgerRecord{},fmt.Errorf("unsupported release artifact schema %q",artifact.SchemaVersion)}
	id,err:=releaseDecisionID(artifact);if err!=nil{return ReleaseLedgerRecord{},err}
	if artifact.DecisionID=="" || artifact.DecisionID!=id{return ReleaseLedgerRecord{},fmt.Errorf("release decision ID does not match artifact content")}
	if err:=os.MkdirAll(filepath.Dir(artifactPath),0o755);err!=nil{return ReleaseLedgerRecord{},err}
	data,err:=json.MarshalIndent(artifact,"","  ");if err!=nil{return ReleaseLedgerRecord{},err}
	f,err:=os.OpenFile(artifactPath,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0o644);if err!=nil{return ReleaseLedgerRecord{},fmt.Errorf("create immutable release artifact: %w",err)}
	if _,err=f.Write(data);err!=nil{f.Close();return ReleaseLedgerRecord{},err};if err=f.Sync();err!=nil{f.Close();return ReleaseLedgerRecord{},err};if err=f.Close();err!=nil{return ReleaseLedgerRecord{},err}
	record:=ReleaseLedgerRecord{SchemaVersion:ReleaseLedgerSchemaVersion,DecisionID:artifact.DecisionID,Status:artifact.Decision.Status,ArtifactPath:artifactPath,ArtifactSHA256:SHA256(data),RecordedAt:time.Now().UTC()}
	if err:=AppendReleaseLedger(ledgerPath,record);err!=nil{return ReleaseLedgerRecord{},err}
	return record,nil
}

func AppendReleaseLedger(path string,record ReleaseLedgerRecord)error{
	if record.SchemaVersion!=ReleaseLedgerSchemaVersion || record.DecisionID=="" || record.ArtifactPath=="" || len(record.ArtifactSHA256)!=64 || record.RecordedAt.IsZero(){return fmt.Errorf("invalid release ledger record")}
	if _,err:=os.Stat(record.ArtifactPath);err!=nil{return fmt.Errorf("release artifact unavailable: %w",err)}
	if err:=os.MkdirAll(filepath.Dir(path),0o755);err!=nil{return err}
	if _,err:=os.Stat(path);err==nil{
		records,err:=LoadReleaseLedger(path);if err!=nil{return err}
		for _,old:=range records{if old.DecisionID==record.DecisionID{return fmt.Errorf("release decision %q already exists",record.DecisionID)}}
	}else if !os.IsNotExist(err){return err}
	data,err:=json.Marshal(record);if err!=nil{return err}
	f,err:=os.OpenFile(path,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0o644);if err!=nil{return err};defer f.Close()
	if _,err=f.Write(append(data,'\n'));err!=nil{return err};return f.Sync()
}

func LoadReleaseLedger(path string)([]ReleaseLedgerRecord,error){
	f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
	scanner:=bufio.NewScanner(f);scanner.Buffer(make([]byte,4096),4*1024*1024)
	var records []ReleaseLedgerRecord;seen:=map[string]bool{}
	for line:=1;scanner.Scan();line++{
		raw:=strings.TrimSpace(scanner.Text());if raw==""{continue}
		var record ReleaseLedgerRecord;if err:=json.Unmarshal([]byte(raw),&record);err!=nil{return nil,fmt.Errorf("decode release ledger line %d: %w",line,err)}
		if record.SchemaVersion!=ReleaseLedgerSchemaVersion || record.DecisionID=="" || record.ArtifactPath=="" || len(record.ArtifactSHA256)!=64 || record.RecordedAt.IsZero(){return nil,fmt.Errorf("invalid release ledger line %d",line)}
		if seen[record.DecisionID]{return nil,fmt.Errorf("duplicate release decision ID %q",record.DecisionID)};seen[record.DecisionID]=true
		records=append(records,record)
	}
	if err:=scanner.Err();err!=nil{return nil,err}
	return records,nil
}

func FindReleaseDecision(ledgerPath,id string)(ReleaseLedgerRecord,error){
	if id==""{return ReleaseLedgerRecord{},fmt.Errorf("decision ID is required")}
	records,err:=LoadReleaseLedger(ledgerPath);if err!=nil{return ReleaseLedgerRecord{},err}
	for _,record:=range records{if record.DecisionID==id{return record,nil}}
	return ReleaseLedgerRecord{},fmt.Errorf("release decision %q not found",id)
}

func VerifyReleaseDecision(ledgerPath,id string)(ReleaseArtifact,ReleaseLedgerRecord,error){
	record,err:=FindReleaseDecision(ledgerPath,id);if err!=nil{return ReleaseArtifact{},ReleaseLedgerRecord{},err}
	data,err:=os.ReadFile(record.ArtifactPath);if err!=nil{return ReleaseArtifact{},record,fmt.Errorf("read release artifact: %w",err)}
	if SHA256(data)!=record.ArtifactSHA256{return ReleaseArtifact{},record,fmt.Errorf("release artifact SHA-256 mismatch")}
	var artifact ReleaseArtifact;if err:=json.Unmarshal(data,&artifact);err!=nil{return ReleaseArtifact{},record,fmt.Errorf("decode release artifact: %w",err)}
	if artifact.SchemaVersion!=ReleaseArtifactSchemaVersion{return ReleaseArtifact{},record,fmt.Errorf("unsupported release artifact schema %q",artifact.SchemaVersion)}
	if artifact.DecisionID!=record.DecisionID || artifact.Decision.Status!=record.Status{return ReleaseArtifact{},record,fmt.Errorf("release artifact identity or status mismatch")}
	idFromContent,err:=releaseDecisionID(artifact);if err!=nil{return ReleaseArtifact{},record,err}
	if idFromContent!=artifact.DecisionID{return ReleaseArtifact{},record,fmt.Errorf("release artifact decision ID mismatch")}
	baselineData,err:=os.ReadFile(artifact.BaselineReportPath);if err!=nil{return ReleaseArtifact{},record,fmt.Errorf("read baseline report: %w",err)}
	if SHA256(baselineData)!=artifact.Baseline.ReportSHA256{return ReleaseArtifact{},record,fmt.Errorf("baseline report SHA-256 mismatch")}
	profile,err:=os.ReadFile(artifact.ProfilePath);if err!=nil{return ReleaseArtifact{},record,fmt.Errorf("read release profile: %w",err)}
	if SHA256(profile)!=artifact.ProfileSHA256{return ReleaseArtifact{},record,fmt.Errorf("release profile SHA-256 mismatch")}
	for _,run:=range artifact.Runs{
		content,err:=os.ReadFile(run.ReportPath);if err!=nil{return ReleaseArtifact{},record,fmt.Errorf("read run %q report: %w",run.RunID,err)}
		if SHA256(content)!=run.ReportSHA256{return ReleaseArtifact{},record,fmt.Errorf("run %q report SHA-256 mismatch",run.RunID)}
	}
	return artifact,record,nil
}
