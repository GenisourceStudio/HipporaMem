package evaluation

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func LoadExperimentRegistry(path string) ([]RegistryEntry, error) {
	f,err:=os.Open(path)
	if err!=nil{return nil,fmt.Errorf("open experiment registry: %w",err)}
	defer f.Close()
	scanner:=bufio.NewScanner(f)
	scanner.Buffer(make([]byte,4096),4*1024*1024)
	var entries []RegistryEntry
	for line:=1;scanner.Scan();line++{
		raw:=strings.TrimSpace(scanner.Text())
		if raw==""{continue}
		var entry RegistryEntry
		if err:=json.Unmarshal([]byte(raw),&entry);err!=nil{return nil,fmt.Errorf("decode registry line %d: %w",line,err)}
		if entry.RunID=="" || entry.ReportPath=="" || entry.ReportSHA256==""{return nil,fmt.Errorf("registry line %d is missing run ID or report integrity metadata",line)}
		if err:=validateDatasetKind(entry.DatasetKind);err!=nil{return nil,fmt.Errorf("registry line %d: %w",line,err)}
		entries=append(entries,entry)
	}
	if err:=scanner.Err();err!=nil{return nil,err}
	return entries,nil
}

func FindExperimentRun(entries []RegistryEntry, runID string) (RegistryEntry,error) {
	var found *RegistryEntry
	for i:=range entries{
		if entries[i].RunID!=runID{continue}
		if found!=nil{return RegistryEntry{},fmt.Errorf("run ID %q is ambiguous: multiple registry entries exist",runID)}
		found=&entries[i]
	}
	if found==nil{return RegistryEntry{},fmt.Errorf("run ID %q not found in experiment registry",runID)}
	return *found,nil
}

func CompareRegisteredRuns(registryPath, baselineID, candidateID string) (Comparison,error) {
	if baselineID=="" || candidateID==""{return Comparison{},fmt.Errorf("baseline and candidate run IDs are required")}
	entries,err:=LoadExperimentRegistry(registryPath)
	if err!=nil{return Comparison{},err}
	baselineEntry,err:=FindExperimentRun(entries,baselineID)
	if err!=nil{return Comparison{},fmt.Errorf("baseline: %w",err)}
	candidateEntry,err:=FindExperimentRun(entries,candidateID)
	if err!=nil{return Comparison{},fmt.Errorf("candidate: %w",err)}
	baseline,err:=loadVerifiedRegistryReport(baselineEntry)
	if err!=nil{return Comparison{},fmt.Errorf("load baseline report: %w",err)}
	candidate,err:=loadVerifiedRegistryReport(candidateEntry)
	if err!=nil{return Comparison{},fmt.Errorf("load candidate report: %w",err)}
	return CompareReports(baseline,candidate)
}

func loadVerifiedRegistryReport(entry RegistryEntry) (Report,error) {
	data,err:=os.ReadFile(entry.ReportPath)
	if err!=nil{return Report{},err}
	if hashBytes(data)!=entry.ReportSHA256{return Report{},fmt.Errorf("report SHA-256 mismatch for run %q",entry.RunID)}
	var report Report
	if err:=json.Unmarshal(data,&report);err!=nil{return Report{},err}
	if report.DatasetKind!=entry.DatasetKind || report.DatasetFingerprint!=entry.DatasetFingerprint || report.Experiment.DatasetVersion!=entry.DatasetVersion {
		return Report{},fmt.Errorf("report dataset metadata does not match registry entry for run %q",entry.RunID)
	}
	return report,nil
}
