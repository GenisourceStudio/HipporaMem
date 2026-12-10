package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"hippora/internal/benchmark"
)

type repeatedOutput struct {
	Summary benchmark.RepeatedSummary `json:"summary"`
	GateFailures []benchmark.RepeatedGateFailure `json:"gate_failures,omitempty"`
	QualityGatePassed *bool `json:"quality_gate_passed,omitempty"`
}

func summarizeRegisteredRuns(registryPath, runIDsCSV, gatesPath, profilePath string) (repeatedOutput,error) {
	if gatesPath!="" && profilePath!="" { return repeatedOutput{},fmt.Errorf("-profile and -gates cannot be combined") }
	var profile *benchmark.EvaluationProfile
	if profilePath!="" { loaded,err:=benchmark.LoadEvaluationProfile(profilePath);if err!=nil{return repeatedOutput{},err};profile=&loaded }
	parts:=strings.Split(runIDsCSV,",")
	if len(parts)<2 { return repeatedOutput{},fmt.Errorf("at least two comma-separated -run-ids are required") }
	seen:=map[string]bool{}
	snapshots:=make([]benchmark.MetricSnapshot,0,len(parts))
	for _,part:=range parts {
		id:=strings.TrimSpace(part)
		if id=="" || seen[id] { return repeatedOutput{},fmt.Errorf("run IDs must be non-empty and unique") }
		seen[id]=true
		record,err:=benchmark.FindRun(registryPath,id)
		if err!=nil { return repeatedOutput{},err }
		if err:=benchmark.VerifyReportArtifact(record);err!=nil { return repeatedOutput{},fmt.Errorf("verify run %q artifact: %w",id,err) }
		snapshot,err:=snapshotFromArtifact(record)
		if err!=nil { return repeatedOutput{},fmt.Errorf("adapt run %q: %w",id,err) }
		if profile!=nil { if err:=benchmark.ValidateProfileForRun(*profile,record);err!=nil{return repeatedOutput{},err};if err:=benchmark.ValidateProfileMetrics(*profile,snapshot);err!=nil{return repeatedOutput{},err} }
		snapshots=append(snapshots,snapshot)
	}
	summary,err:=benchmark.SummarizeSnapshots(snapshots)
	if err!=nil { return repeatedOutput{},err }
	output:=repeatedOutput{Summary:summary}
	if profile!=nil && len(profile.RepeatedGates)>0 {
		failures,err:=benchmark.EvaluateRepeatedGates(summary,profile.RepeatedGates);if err!=nil{return repeatedOutput{},err}
		passed:=len(failures)==0;output.GateFailures=failures;output.QualityGatePassed=&passed
	}
	if gatesPath!="" {
		data,err:=os.ReadFile(gatesPath)
		if err!=nil { return repeatedOutput{},fmt.Errorf("read repeated quality gates: %w",err) }
		var gates map[string]benchmark.RepeatedMetricGate
		if err:=json.Unmarshal(data,&gates);err!=nil { return repeatedOutput{},fmt.Errorf("decode repeated quality gates: %w",err) }
		failures,err:=benchmark.EvaluateRepeatedGates(summary,gates)
		if err!=nil { return repeatedOutput{},err }
		passed:=len(failures)==0
		output.GateFailures=failures
		output.QualityGatePassed=&passed
	}
	return output,nil
}
