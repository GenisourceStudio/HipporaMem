package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const EvaluationProfileSchemaVersion = "evaluation-profile-v1"

type EvaluationProfile struct {
	SchemaVersion string `json:"schema_version"`
	ProfileID string `json:"profile_id"`
	Domain string `json:"domain"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version,omitempty"`
	RequiredMetrics []string `json:"required_metrics,omitempty"`
	ComparisonGates map[string]MetricGate `json:"comparison_gates,omitempty"`
	RepeatedGates map[string]RepeatedMetricGate `json:"repeated_gates,omitempty"`
	ReleasePolicy *ReleasePolicy `json:"release_policy,omitempty"`
}

func ValidateEvaluationProfile(profile EvaluationProfile) error {
	if profile.SchemaVersion!=EvaluationProfileSchemaVersion{return fmt.Errorf("unsupported evaluation profile schema version %q",profile.SchemaVersion)}
	if strings.TrimSpace(profile.ProfileID)=="" || strings.TrimSpace(profile.Domain)==""{return fmt.Errorf("profile ID and domain are required")}
	if err:=ValidateDatasetKind(profile.DatasetKind);err!=nil{return err}
	if len(profile.RequiredMetrics)==0 && len(profile.ComparisonGates)==0 && len(profile.RepeatedGates)==0 && profile.ReleasePolicy==nil{return fmt.Errorf("evaluation profile must define required metrics, gates, or a release policy")}
	if profile.ReleasePolicy!=nil { if err:=ValidateReleasePolicy(*profile.ReleasePolicy);err!=nil{return fmt.Errorf("invalid release policy: %w",err)} }
	seen:=map[string]bool{}
	for _,name:=range profile.RequiredMetrics{
		if strings.TrimSpace(name)=="" || seen[name]{return fmt.Errorf("required metric names must be non-empty and unique")}
		seen[name]=true
	}
	for name,gate:=range profile.ComparisonGates{
		if strings.TrimSpace(name)=="" || (gate.Min==nil && gate.Max==nil){return fmt.Errorf("comparison gate %q must define min or max",name)}
		if gate.Min!=nil && (!finite(*gate.Min)){return fmt.Errorf("comparison gate %q has non-finite minimum",name)}
		if gate.Max!=nil && (!finite(*gate.Max)){return fmt.Errorf("comparison gate %q has non-finite maximum",name)}
		if gate.Min!=nil && gate.Max!=nil && *gate.Min>*gate.Max{return fmt.Errorf("comparison gate %q minimum exceeds maximum",name)}
	}
	for name,gate:=range profile.RepeatedGates{
		if strings.TrimSpace(name)=="" || (gate.MinMean==nil && gate.MaxMean==nil && gate.MaxStdDev==nil && gate.MaxCoefficientOfVariation==nil){return fmt.Errorf("repeated gate %q has no threshold",name)}
		if gate.MinMean!=nil && !finite(*gate.MinMean){return fmt.Errorf("repeated gate %q has non-finite min_mean",name)}
		if gate.MaxMean!=nil && !finite(*gate.MaxMean){return fmt.Errorf("repeated gate %q has non-finite max_mean",name)}
		if gate.MinMean!=nil && gate.MaxMean!=nil && *gate.MinMean>*gate.MaxMean{return fmt.Errorf("repeated gate %q min_mean exceeds max_mean",name)}
		if gate.MaxStdDev!=nil && (!finite(*gate.MaxStdDev)||*gate.MaxStdDev<0){return fmt.Errorf("repeated gate %q max_std_dev must be finite and non-negative",name)}
		if gate.MaxCoefficientOfVariation!=nil && (!finite(*gate.MaxCoefficientOfVariation)||*gate.MaxCoefficientOfVariation<0){return fmt.Errorf("repeated gate %q max coefficient of variation must be finite and non-negative",name)}
	}
	return nil
}

func LoadEvaluationProfile(path string) (EvaluationProfile,error) {
	data,err:=os.ReadFile(path);if err!=nil{return EvaluationProfile{},fmt.Errorf("read evaluation profile: %w",err)}
	var profile EvaluationProfile
	if err:=json.Unmarshal(data,&profile);err!=nil{return EvaluationProfile{},fmt.Errorf("decode evaluation profile: %w",err)}
	if err:=ValidateEvaluationProfile(profile);err!=nil{return EvaluationProfile{},err}
	return profile,nil
}

func ValidateProfileForRun(profile EvaluationProfile, record RunRecord) error {
	if err:=ValidateEvaluationProfile(profile);err!=nil{return err}
	if profile.Domain!=record.Domain{return fmt.Errorf("profile domain %q does not match run domain %q",profile.Domain,record.Domain)}
	if profile.DatasetKind!=record.DatasetKind{return fmt.Errorf("profile dataset kind %q does not match run dataset kind %q",profile.DatasetKind,record.DatasetKind)}
	if profile.DatasetVersion!="" && profile.DatasetVersion!=record.DatasetVersion{return fmt.Errorf("profile dataset version %q does not match run dataset version %q",profile.DatasetVersion,record.DatasetVersion)}
	return nil
}

func ValidateProfileMetrics(profile EvaluationProfile, snapshot MetricSnapshot) error {
	if profile.Domain!=snapshot.Domain || profile.DatasetKind!=snapshot.DatasetKind || (profile.DatasetVersion!="" && profile.DatasetVersion!=snapshot.DatasetVersion){return fmt.Errorf("evaluation profile %q does not match metric snapshot provenance",profile.ProfileID)}
	for _,name:=range profile.RequiredMetrics{if _,ok:=snapshot.Metrics[name];!ok{return fmt.Errorf("evaluation profile %q requires missing metric %q",profile.ProfileID,name)}}
	for name:=range profile.ComparisonGates{if _,ok:=snapshot.Metrics[name];!ok{return fmt.Errorf("evaluation profile %q gates missing metric %q",profile.ProfileID,name)}}
	for name:=range profile.RepeatedGates{if _,ok:=snapshot.Metrics[name];!ok{return fmt.Errorf("evaluation profile %q gates missing metric %q",profile.ProfileID,name)}}
	if profile.ReleasePolicy!=nil { for name:=range profile.ReleasePolicy.ConfidenceGates { if _,ok:=snapshot.Metrics[name];!ok{return fmt.Errorf("evaluation profile %q confidence-gates missing metric %q",profile.ProfileID,name)} } }
	return nil
}
