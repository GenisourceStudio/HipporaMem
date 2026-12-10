package main

import (
	"encoding/json"
	"fmt"
	"os"

	"hippora/internal/benchmark"
	consolidationeval "hippora/internal/consolidation/evaluation"
	retrievaleval "hippora/internal/retrieval/evaluation"
)

type retrievalArtifact struct { Report retrievaleval.Report `json:"report"` }

type comparisonOutput struct {
	Comparison benchmark.Comparison `json:"comparison"`
	GateFailures []benchmark.GateFailure `json:"gate_failures,omitempty"`
	QualityGatePassed *bool `json:"quality_gate_passed,omitempty"`
}

func compareRegisteredRuns(registryPath, baselineID, candidateID, gatesPath, profilePath string) (comparisonOutput, error) {
	baseRecord, err := benchmark.FindRun(registryPath, baselineID)
	if err != nil { return comparisonOutput{}, fmt.Errorf("baseline: %w",err) }
	candidateRecord, err := benchmark.FindRun(registryPath, candidateID)
	if err != nil { return comparisonOutput{}, fmt.Errorf("candidate: %w",err) }
	if err:=benchmark.VerifyReportArtifact(baseRecord); err!=nil { return comparisonOutput{}, fmt.Errorf("verify baseline artifact: %w",err) }
	if err:=benchmark.VerifyReportArtifact(candidateRecord); err!=nil { return comparisonOutput{}, fmt.Errorf("verify candidate artifact: %w",err) }
	if baseRecord.Domain!=candidateRecord.Domain { return comparisonOutput{}, fmt.Errorf("cross-domain comparison is prohibited: %q vs %q",baseRecord.Domain,candidateRecord.Domain) }
	baseSnapshot,err:=snapshotFromArtifact(baseRecord)
	if err!=nil { return comparisonOutput{}, fmt.Errorf("adapt baseline: %w",err) }
	candidateSnapshot,err:=snapshotFromArtifact(candidateRecord)
	if err!=nil { return comparisonOutput{}, fmt.Errorf("adapt candidate: %w",err) }
	if profilePath!="" {
		if gatesPath!="" { return comparisonOutput{},fmt.Errorf("-profile and -gates cannot be combined") }
		profile,err:=benchmark.LoadEvaluationProfile(profilePath);if err!=nil{return comparisonOutput{},err}
		if err:=benchmark.ValidateProfileForRun(profile,baseRecord);err!=nil{return comparisonOutput{},fmt.Errorf("baseline profile: %w",err)}
		if err:=benchmark.ValidateProfileForRun(profile,candidateRecord);err!=nil{return comparisonOutput{},fmt.Errorf("candidate profile: %w",err)}
		if err:=benchmark.ValidateProfileMetrics(profile,baseSnapshot);err!=nil{return comparisonOutput{},err}
		if err:=benchmark.ValidateProfileMetrics(profile,candidateSnapshot);err!=nil{return comparisonOutput{},err}
		if len(profile.ComparisonGates)>0 { gatesData,marshalErr:=json.Marshal(profile.ComparisonGates);if marshalErr!=nil{return comparisonOutput{},marshalErr};gatesPathData:=gatesData;_ = gatesPathData }
		if len(profile.ComparisonGates)>0 {
			failures,gateErr:=benchmark.EvaluateMetricGates(candidateSnapshot,profile.ComparisonGates);if gateErr!=nil{return comparisonOutput{},gateErr}
			passed:=len(failures)==0;output:=comparisonOutput{GateFailures:failures,QualityGatePassed:&passed}
			comparison,cmpErr:=benchmark.CompareSnapshots(baseSnapshot,candidateSnapshot);if cmpErr!=nil{return comparisonOutput{},cmpErr};output.Comparison=comparison;return output,nil
		}
	}
	comparison,err:=benchmark.CompareSnapshots(baseSnapshot,candidateSnapshot)
	if err!=nil { return comparisonOutput{},err }
	output:=comparisonOutput{Comparison:comparison}
	if gatesPath!="" {
		data,err:=os.ReadFile(gatesPath);if err!=nil{return comparisonOutput{},fmt.Errorf("read quality gates: %w",err)}
		var gates map[string]benchmark.MetricGate
		if err:=json.Unmarshal(data,&gates);err!=nil{return comparisonOutput{},fmt.Errorf("decode quality gates: %w",err)}
		failures,err:=benchmark.EvaluateMetricGates(candidateSnapshot,gates);if err!=nil{return comparisonOutput{},err}
		passed:=len(failures)==0
		output.GateFailures=failures
		output.QualityGatePassed=&passed
	}
	return output,nil
}

func snapshotFromArtifact(record benchmark.RunRecord) (benchmark.MetricSnapshot,error) {
	data,err:=os.ReadFile(record.ReportPath);if err!=nil{return benchmark.MetricSnapshot{},err}
	var snapshot benchmark.MetricSnapshot
	switch record.Domain {
	case "retrieval":
		var artifact retrievalArtifact
		if err:=json.Unmarshal(data,&artifact);err!=nil{return benchmark.MetricSnapshot{},err}
		snapshot,err=retrievaleval.ToMetricSnapshot(record.RunID,artifact.Report)
	case "consolidation":
		var report consolidationeval.Report
		if err:=json.Unmarshal(data,&report);err!=nil{return benchmark.MetricSnapshot{},err}
		snapshot,err=consolidationeval.ToMetricSnapshot(record.RunID,report)
	default:
		return benchmark.MetricSnapshot{},fmt.Errorf("no metric adapter registered for domain %q",record.Domain)
	}
	if err!=nil{return benchmark.MetricSnapshot{},err}
	if snapshot.Domain!=record.Domain || snapshot.DatasetKind!=record.DatasetKind || snapshot.DatasetVersion!=record.DatasetVersion || snapshot.DatasetFingerprint!=record.DatasetFingerprint {
		return benchmark.MetricSnapshot{},fmt.Errorf("report metadata does not match registry record for run %q",record.RunID)
	}
	return snapshot,nil
}
