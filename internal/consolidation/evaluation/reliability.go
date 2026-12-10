package evaluation

import (
	"fmt"
	"math"
	"sort"
)

type AnnotationReliability struct {
	TotalCases int `json:"total_cases"`
	AnnotatorCount int `json:"annotator_count"`
	ActionAgreement int `json:"action_agreement"`
	ActionRawAgreement float64 `json:"action_raw_agreement"`
	ActionCohensKappa *float64 `json:"action_cohens_kappa,omitempty"`
	ActionKappaUndefinedReason string `json:"action_kappa_undefined_reason,omitempty"`
	TargetExactAgreement int `json:"target_exact_agreement"`
	TargetExactAgreementRate float64 `json:"target_exact_agreement_rate"`
	TargetMeanJaccard float64 `json:"target_mean_jaccard"`
	SurvivorApplicableCases int `json:"survivor_applicable_cases"`
	SurvivorExactAgreement int `json:"survivor_exact_agreement"`
	SurvivorExactAgreementRate float64 `json:"survivor_exact_agreement_rate"`
	LabelExactAgreement int `json:"label_exact_agreement"`
	LabelExactAgreementRate float64 `json:"label_exact_agreement_rate"`
	DisagreementCounts map[string]int `json:"disagreement_counts"`
}

func AnalyzeAnnotationReliability(dataset Dataset, annotations []Annotation) (AnnotationReliability, error) {
	if err := ValidateAnnotations(dataset, annotations); err != nil { return AnnotationReliability{}, err }
	grouped := map[string][]Annotation{}
	annotators := map[string]bool{}
	for _, a := range annotations { grouped[a.CaseID] = append(grouped[a.CaseID], a); annotators[a.AnnotatorID] = true }
	r := AnnotationReliability{TotalCases:len(dataset.Cases), AnnotatorCount:len(annotators), DisagreementCounts:map[string]int{}}
	var jaccard float64
	var both []string
	for _, c := range dataset.Cases {
		p := grouped[c.ID]
		a,b := p[0],p[1]
		if a.ExpectedAction == b.ExpectedAction { r.ActionAgreement++ } else { r.DisagreementCounts["expected_action"]++ }
		if sameStrings(a.ExpectedTargetIDs,b.ExpectedTargetIDs) { r.TargetExactAgreement++ } else { r.DisagreementCounts["expected_target_ids"]++ }
		jaccard += stringSetJaccard(a.ExpectedTargetIDs,b.ExpectedTargetIDs)
		if a.ExpectedSurvivorID != b.ExpectedSurvivorID { r.DisagreementCounts["expected_survivor_id"]++ }
		if a.ExpectedSurvivorID != "" || b.ExpectedSurvivorID != "" {
			r.SurvivorApplicableCases++
			if a.ExpectedSurvivorID == b.ExpectedSurvivorID { r.SurvivorExactAgreement++ }
		}
		if sameStrings(a.Labels,b.Labels) { r.LabelExactAgreement++ } else { r.DisagreementCounts["labels"]++ }
		both = append(both,string(a.ExpectedAction),string(b.ExpectedAction))
	}
	n := float64(r.TotalCases)
	r.ActionRawAgreement=float64(r.ActionAgreement)/n
	r.TargetExactAgreementRate=float64(r.TargetExactAgreement)/n
	r.TargetMeanJaccard=jaccard/n
	r.LabelExactAgreementRate=float64(r.LabelExactAgreement)/n
	if r.SurvivorApplicableCases>0 { r.SurvivorExactAgreementRate=float64(r.SurvivorExactAgreement)/float64(r.SurvivorApplicableCases) }
	kappa, reason := cohensKappa(both)
	if reason != "" { r.ActionKappaUndefinedReason=reason } else { r.ActionCohensKappa=&kappa }
	return r,nil
}

func cohensKappa(labels []string) (float64,string) {
	if len(labels)==0 || len(labels)%2!=0 { return 0,"requires paired labels" }
	categories:=map[string]bool{}
	countA,countB:=map[string]int{},map[string]int{}
	agree:=0
	for i:=0;i<len(labels);i+=2 {
		a,b:=labels[i],labels[i+1]; categories[a]=true;categories[b]=true;countA[a]++;countB[b]++
		if a==b { agree++ }
	}
	po:=float64(agree)/float64(len(labels)/2)
	pe:=0.0
	for c:=range categories { pe += float64(countA[c])*float64(countB[c]) }
	pe /= float64((len(labels)/2)*(len(labels)/2))
	if math.Abs(1-pe)<1e-12 {
		if math.Abs(1-po)<1e-12 { return 1,"" }
		return 0,"expected chance agreement is 1; kappa denominator is zero"
	}
	return (po-pe)/(1-pe),""
}

func stringSetJaccard(a,b []string) float64 {
	aa,bb:=map[string]bool{},map[string]bool{}
	for _,v:=range a { aa[v]=true }; for _,v:=range b { bb[v]=true }
	union,intersection:=0,0
	for v:=range aa { union++;if bb[v] { intersection++ } }
	for v:=range bb { if !aa[v] { union++ } }
	if union==0 { return 1 }
	return float64(intersection)/float64(union)
}

var _ = fmt.Sprintf
var _ = sort.Strings
