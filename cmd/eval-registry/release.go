package main

import (
	"fmt"
	"strings"

	"hippora/internal/benchmark"
)

func releaseRegisteredRuns(registryPath, baselineRegistryPath, baselineID, runIDsCSV, profilePath string) (benchmark.ReleaseDecision,error) {
	if baselineID=="" || runIDsCSV=="" || profilePath=="" { return benchmark.ReleaseDecision{},fmt.Errorf("-baseline-ref, -run-ids, and -profile are required for release") }
	profile,err:=benchmark.LoadEvaluationProfile(profilePath)
	if err!=nil{return benchmark.ReleaseDecision{},err}
	if profile.ReleasePolicy==nil{return benchmark.ReleaseDecision{},fmt.Errorf("evaluation profile %q has no release_policy",profile.ProfileID)}
	baseline,err:=benchmark.VerifyBaseline(registryPath,baselineRegistryPath,baselineID)
	if err!=nil{return benchmark.ReleaseDecision{},err}
	if err:=benchmark.ValidateProfileForRun(profile,benchmark.RunRecord{Domain:baseline.Domain,DatasetKind:baseline.DatasetKind,DatasetVersion:baseline.DatasetVersion});err!=nil{return benchmark.ReleaseDecision{},fmt.Errorf("baseline profile: %w",err)}
	parts:=strings.Split(runIDsCSV,",")
	if len(parts)<2{return benchmark.ReleaseDecision{},fmt.Errorf("release requires at least two repeated candidate run IDs")}
	comparisons:=make([]benchmark.Comparison,0,len(parts))
	var comparisonFailures []benchmark.GateFailure
	for _,part:=range parts {
		id:=strings.TrimSpace(part)
		if id=="" {return benchmark.ReleaseDecision{},fmt.Errorf("run IDs must be non-empty")}
		output,err:=compareRegisteredRuns(registryPath,baseline.RunID,id,"",profilePath)
		if err!=nil{return benchmark.ReleaseDecision{},fmt.Errorf("compare candidate %q: %w",id,err)}
		comparisons=append(comparisons,output.Comparison)
		comparisonFailures=append(comparisonFailures,output.GateFailures...)
	}
	repeated,err:=summarizeRegisteredRuns(registryPath,runIDsCSV,"",profilePath)
	if err!=nil{return benchmark.ReleaseDecision{},err}
	return benchmark.DecideRelease(comparisons,repeated.Summary,comparisonFailures,repeated.GateFailures,*profile.ReleasePolicy)
}
