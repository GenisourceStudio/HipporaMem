package benchmark

import (
	"fmt"
	"sort"
)

type ReleaseStatus string

const (
	ReleaseApproved ReleaseStatus = "APPROVED"
	ReleaseRejected ReleaseStatus = "REJECTED"
	ReleaseInconclusive ReleaseStatus = "INCONCLUSIVE"
)

type ReleasePolicy struct {
	MinRepeatedRuns int `json:"min_repeated_runs"`
	MinSamplesPerRun int `json:"min_samples_per_run"`
	RejectOnRegression bool `json:"reject_on_regression"`
	ConfidenceGates map[string]MetricGate `json:"confidence_gates,omitempty"`
}

type ConfidenceAssessment struct {
	Metric string `json:"metric"`
	Direction MetricDirection `json:"direction"`
	Lower float64 `json:"ci95_lower"`
	Upper float64 `json:"ci95_upper"`
	Threshold float64 `json:"threshold"`
	Operator string `json:"operator"`
	Status ReleaseStatus `json:"status"`
}

type ReleaseDecision struct {
	Status ReleaseStatus `json:"status"`
	Reasons []string `json:"reasons,omitempty"`
	Comparisons int `json:"comparisons"`
	RepeatedRuns int `json:"repeated_runs"`
	Confidence []ConfidenceAssessment `json:"confidence_assessments,omitempty"`
}

func ValidateReleasePolicy(policy ReleasePolicy) error {
	if policy.MinRepeatedRuns < 2 { return fmt.Errorf("release policy min_repeated_runs must be at least 2") }
	if policy.MinSamplesPerRun < 0 { return fmt.Errorf("release policy min_samples_per_run cannot be negative") }
	for name, gate := range policy.ConfidenceGates {
		if name == "" || (gate.Min == nil && gate.Max == nil) { return fmt.Errorf("confidence gate %q must define min or max", name) }
		if gate.Min != nil && !finite(*gate.Min) { return fmt.Errorf("confidence gate %q minimum is not finite", name) }
		if gate.Max != nil && !finite(*gate.Max) { return fmt.Errorf("confidence gate %q maximum is not finite", name) }
		if gate.Min != nil && gate.Max != nil && *gate.Min > *gate.Max { return fmt.Errorf("confidence gate %q minimum exceeds maximum", name) }
	}
	return nil
}

// DecideRelease combines regression evidence, ordinary quality gates, repeated
// stability gates, minimum evidence requirements, and confidence-bound gates.
// Missing or insufficient evidence is INCONCLUSIVE rather than silently approved.
func DecideRelease(comparisons []Comparison, repeated RepeatedSummary, comparisonFailures []GateFailure, repeatedFailures []RepeatedGateFailure, policy ReleasePolicy) (ReleaseDecision, error) {
	if err := ValidateReleasePolicy(policy); err != nil { return ReleaseDecision{}, err }
	decision := ReleaseDecision{Status:ReleaseApproved,Comparisons:len(comparisons),RepeatedRuns:len(repeated.RunIDs)}
	reject := func(reason string) { decision.Status=ReleaseRejected; decision.Reasons=append(decision.Reasons,reason) }
	inconclusive := func(reason string) { if decision.Status!=ReleaseRejected { decision.Status=ReleaseInconclusive }; decision.Reasons=append(decision.Reasons,reason) }
	if len(comparisons)==0 { return ReleaseDecision{},fmt.Errorf("at least one baseline comparison is required") }
	if repeated.Domain=="" || len(repeated.RunIDs)==0 || len(repeated.Metrics)==0 { return ReleaseDecision{},fmt.Errorf("repeated evaluation evidence is incomplete") }
	if len(repeated.RunIDs)<policy.MinRepeatedRuns { inconclusive(fmt.Sprintf("requires at least %d repeated runs; got %d",policy.MinRepeatedRuns,len(repeated.RunIDs))) }
	if len(comparisons)!=len(repeated.RunIDs) { return ReleaseDecision{},fmt.Errorf("comparison count %d does not match repeated run count %d",len(comparisons),len(repeated.RunIDs)) }
	repeatedIDs:=make(map[string]bool,len(repeated.RunIDs))
	for _,id:=range repeated.RunIDs { if id=="" || repeatedIDs[id] { return ReleaseDecision{},fmt.Errorf("repeated evaluation contains empty or duplicate run IDs") }; repeatedIDs[id]=true }
	comparedIDs:=make(map[string]bool,len(comparisons))
	baselineRunID:=""
	for _,comparison:=range comparisons {
		if comparison.BaselineRunID=="" || comparison.CandidateRunID=="" || len(comparison.Metrics)==0 { return ReleaseDecision{},fmt.Errorf("release comparison is missing run identity or metrics") }
		if comparison.Domain!=repeated.Domain || comparison.DatasetKind!=repeated.DatasetKind || comparison.DatasetVersion!=repeated.DatasetVersion || comparison.DatasetFingerprint!=repeated.DatasetFingerprint {
			return ReleaseDecision{},fmt.Errorf("comparison evidence does not match repeated evaluation provenance")
		}
		if !repeatedIDs[comparison.CandidateRunID] || comparedIDs[comparison.CandidateRunID] { return ReleaseDecision{},fmt.Errorf("comparison candidate %q is absent or duplicated in repeated evaluation",comparison.CandidateRunID) }
		comparedIDs[comparison.CandidateRunID]=true
		if baselineRunID=="" { baselineRunID=comparison.BaselineRunID } else if comparison.BaselineRunID!=baselineRunID { return ReleaseDecision{},fmt.Errorf("release comparisons must share one baseline run") }
	}
	metricNames:=make([]string,0,len(repeated.Metrics));for name:=range repeated.Metrics{metricNames=append(metricNames,name)};sort.Strings(metricNames)
	requiredSamples:=policy.MinSamplesPerRun;if requiredSamples<1{requiredSamples=1}
	for _,name:=range metricNames {
		metric:=repeated.Metrics[name]
		if metric.SamplesPerRun<requiredSamples {
			inconclusive(fmt.Sprintf("metric %q has %d samples per run; requires %d",name,metric.SamplesPerRun,requiredSamples))
		}
	}
	if policy.RejectOnRegression {
		for _, comparison := range comparisons {
			names:=make([]string,0,len(comparison.Metrics));for name:=range comparison.Metrics{names=append(names,name)};sort.Strings(names)
			for _,name:=range names { if comparison.Metrics[name].Regression { reject(fmt.Sprintf("regression detected in metric %q for candidate run %q",name,comparison.CandidateRunID)) } }
		}
	}
	if len(comparisonFailures)>0 { reject(fmt.Sprintf("%d comparison quality gate failure(s)",len(comparisonFailures))) }
	if len(repeatedFailures)>0 { reject(fmt.Sprintf("%d repeated quality gate failure(s)",len(repeatedFailures))) }
	names:=make([]string,0,len(policy.ConfidenceGates));for name:=range policy.ConfidenceGates{names=append(names,name)};sort.Strings(names)
	for _,name:=range names {
		metric,ok:=repeated.Metrics[name]
		if !ok { inconclusive(fmt.Sprintf("confidence gate metric %q is missing",name));continue }
		if metric.SamplesPerRun<policy.MinSamplesPerRun { inconclusive(fmt.Sprintf("metric %q has %d samples per run; requires %d",name,metric.SamplesPerRun,policy.MinSamplesPerRun));continue }
		gate:=policy.ConfidenceGates[name]
		if !finite(metric.CI95Lower) || !finite(metric.CI95Upper) || metric.CI95Lower>metric.CI95Upper { return ReleaseDecision{},fmt.Errorf("metric %q has an invalid confidence interval",name) }
		assessment:=ConfidenceAssessment{Metric:name,Direction:metric.Direction,Lower:metric.CI95Lower,Upper:metric.CI95Upper}
		switch metric.Direction {
		case MetricHigherIsBetter:
			if gate.Min==nil || gate.Max!=nil { return ReleaseDecision{},fmt.Errorf("higher-is-better confidence gate %q requires min only",name) }
			assessment.Threshold=*gate.Min;assessment.Operator="ci95_lower >= min"
			if metric.CI95Upper<*gate.Min { assessment.Status=ReleaseRejected;reject(fmt.Sprintf("metric %q confidence interval is below minimum",name))
			} else if metric.CI95Lower<*gate.Min { assessment.Status=ReleaseInconclusive;inconclusive(fmt.Sprintf("metric %q confidence interval overlaps minimum",name))
			} else { assessment.Status=ReleaseApproved }
		case MetricLowerIsBetter:
			if gate.Max==nil || gate.Min!=nil { return ReleaseDecision{},fmt.Errorf("lower-is-better confidence gate %q requires max only",name) }
			assessment.Threshold=*gate.Max;assessment.Operator="ci95_upper <= max"
			if metric.CI95Lower>*gate.Max { assessment.Status=ReleaseRejected;reject(fmt.Sprintf("metric %q confidence interval is above maximum",name))
			} else if metric.CI95Upper>*gate.Max { assessment.Status=ReleaseInconclusive;inconclusive(fmt.Sprintf("metric %q confidence interval overlaps maximum",name))
			} else { assessment.Status=ReleaseApproved }
		default:
			return ReleaseDecision{},fmt.Errorf("metric %q has invalid direction %q",name,metric.Direction)
		}
		decision.Confidence=append(decision.Confidence,assessment)
	}
	return decision,nil
}
