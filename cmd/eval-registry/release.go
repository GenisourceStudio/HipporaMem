package main

import (
	"fmt"
	"os"
	"strings"

	"hippora/internal/benchmark"
)

func releaseRegisteredRuns(registryPath, baselineRegistryPath, baselineID, runIDsCSV, profilePath string) (benchmark.ReleaseArtifact,error) {
	if baselineID=="" || runIDsCSV=="" || profilePath=="" { return benchmark.ReleaseArtifact{},fmt.Errorf("-baseline-ref, -run-ids, and -profile are required for release") }
	profile,err:=benchmark.LoadEvaluationProfile(profilePath)
	if err!=nil{return benchmark.ReleaseArtifact{},err}
	if profile.ReleasePolicy==nil{return benchmark.ReleaseArtifact{},fmt.Errorf("evaluation profile %q has no release_policy",profile.ProfileID)}
	baseline,err:=benchmark.VerifyBaseline(registryPath,baselineRegistryPath,baselineID)
	if err!=nil{return benchmark.ReleaseArtifact{},err}
	if err:=benchmark.ValidateProfileForRun(profile,benchmark.RunRecord{Domain:baseline.Domain,DatasetKind:baseline.DatasetKind,DatasetVersion:baseline.DatasetVersion});err!=nil{return benchmark.ReleaseArtifact{},fmt.Errorf("baseline profile: %w",err)}
	parts:=strings.Split(runIDsCSV,",")
	if len(parts)<2{return benchmark.ReleaseArtifact{},fmt.Errorf("release requires at least two repeated candidate run IDs")}
	baselineRun,err:=benchmark.FindRun(registryPath,baseline.RunID);if err!=nil{return benchmark.ReleaseArtifact{},err}
	comparisons:=make([]benchmark.Comparison,0,len(parts))
	runEvidence:=make([]benchmark.ReleaseRunEvidence,0,len(parts))
	var comparisonFailures []benchmark.GateFailure
	for _,part:=range parts {
		id:=strings.TrimSpace(part)
		if id=="" {return benchmark.ReleaseArtifact{},fmt.Errorf("run IDs must be non-empty")}
		output,err:=compareRegisteredRuns(registryPath,baseline.RunID,id,"",profilePath)
		if err!=nil{return benchmark.ReleaseArtifact{},fmt.Errorf("compare candidate %q: %w",id,err)}
		comparisons=append(comparisons,output.Comparison)
		record,recordErr:=benchmark.FindRun(registryPath,id);if recordErr!=nil{return benchmark.ReleaseArtifact{},recordErr}
		runEvidence=append(runEvidence,benchmark.ReleaseRunEvidence{RunID:record.RunID,ReportPath:record.ReportPath,ReportSHA256:record.ReportSHA256})
		comparisonFailures=append(comparisonFailures,output.GateFailures...)
	}
	repeated,err:=summarizeRegisteredRuns(registryPath,runIDsCSV,"",profilePath)
	if err!=nil{return benchmark.ReleaseArtifact{},err}
	decision,err:=benchmark.DecideRelease(comparisons,repeated.Summary,comparisonFailures,repeated.GateFailures,*profile.ReleasePolicy)
	if err!=nil{return benchmark.ReleaseArtifact{},err}
	profileBytes,err:=os.ReadFile(profilePath);if err!=nil{return benchmark.ReleaseArtifact{},err}
	return benchmark.NewReleaseArtifact(decision,baseline,runEvidence,profilePath,benchmark.SHA256(profileBytes),baselineRun.ReportPath,comparisons,repeated.Summary,comparisonFailures,repeated.GateFailures)
}
