package evaluation

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	consolidation "hippora/internal/consolidation/domain"
)

// Annotation is one human annotator's independent judgment for a case.
type Annotation struct {
	CaseID string `json:"case_id"`
	AnnotatorID string `json:"annotator_id"`
	ExpectedAction consolidation.Action `json:"expected_action"`
	ExpectedTargetIDs []string `json:"expected_target_ids,omitempty"`
	ExpectedSurvivorID string `json:"expected_survivor_id,omitempty"`
	Labels []string `json:"labels,omitempty"`
	Notes string `json:"notes,omitempty"`
	AnnotatedAt time.Time `json:"annotated_at"`
}

// Adjudication is an explicit final decision for a disputed case.
type Adjudication struct {
	CaseID string `json:"case_id"`
	AdjudicatorID string `json:"adjudicator_id"`
	Final Case `json:"final"`
	Rationale string `json:"rationale"`
	DecidedAt time.Time `json:"decided_at"`
}

type AnnotationDisagreement struct {
	CaseID string `json:"case_id"`
	Annotators []string `json:"annotators"`
	Fields []string `json:"fields"`
}

type AnnotationReview struct {
	CaseID string `json:"case_id"`
	AnnotationCount int `json:"annotation_count"`
	Agreed bool `json:"agreed"`
	Disagreement *AnnotationDisagreement `json:"disagreement,omitempty"`
}

// ValidateAnnotations requires exactly two independent annotators per case.
func ValidateAnnotations(dataset Dataset, annotations []Annotation) error {
	if _,err:=ValidateDataset(dataset);err!=nil{return err}
	expected:=map[string]bool{};for _,c:=range dataset.Cases{expected[c.ID]=true}
	seen:=map[string]bool{}
	counts:=map[string]int{}
	for _,a:=range annotations{
		if !expected[a.CaseID]{return fmt.Errorf("annotation references unknown case %q",a.CaseID)}
		if strings.TrimSpace(a.AnnotatorID)==""{return fmt.Errorf("case %q annotation requires annotator ID",a.CaseID)}
		if !validAction(a.ExpectedAction){return fmt.Errorf("case %q has invalid annotated action %q",a.CaseID,a.ExpectedAction)}
		if err:=validateCase(Case{ID:a.CaseID,Description:"annotation",ExpectedAction:a.ExpectedAction,ExpectedTargetIDs:a.ExpectedTargetIDs,ExpectedSurvivorID:a.ExpectedSurvivorID,Labels:a.Labels});err!=nil{return fmt.Errorf("case %q annotation: %w",a.CaseID,err)}
		if a.AnnotatedAt.IsZero(){return fmt.Errorf("case %q annotation timestamp is required",a.CaseID)}
		key:=a.CaseID+"\x00"+a.AnnotatorID
		if seen[key]{return fmt.Errorf("duplicate annotation for case %q by %q",a.CaseID,a.AnnotatorID)}
		seen[key]=true;counts[a.CaseID]++
	}
	for id:=range expected{if counts[id]!=2{return fmt.Errorf("case %q requires exactly two independent annotations; got %d",id,counts[id])}}
	return nil
}

func ReviewAnnotations(dataset Dataset, annotations []Annotation) ([]AnnotationReview,error) {
	if err:=ValidateAnnotations(dataset,annotations);err!=nil{return nil,err}
	grouped:=map[string][]Annotation{};for _,a:=range annotations{grouped[a.CaseID]=append(grouped[a.CaseID],a)}
	reviews:=make([]AnnotationReview,0,len(dataset.Cases))
	for _,c:=range dataset.Cases{
		pair:=grouped[c.ID]; fields:=annotationDifferences(pair[0],pair[1])
		review:=AnnotationReview{CaseID:c.ID,AnnotationCount:2,Agreed:len(fields)==0}
		if len(fields)>0{names:=[]string{pair[0].AnnotatorID,pair[1].AnnotatorID};sort.Strings(names);review.Disagreement=&AnnotationDisagreement{CaseID:c.ID,Annotators:names,Fields:fields}}
		reviews=append(reviews,review)
	}
	return reviews,nil
}

func annotationDifferences(a,b Annotation) []string {
	fields:=[]string{}
	if a.ExpectedAction!=b.ExpectedAction{fields=append(fields,"expected_action")}
	if !sameStrings(a.ExpectedTargetIDs,b.ExpectedTargetIDs){fields=append(fields,"expected_target_ids")}
	if a.ExpectedSurvivorID!=b.ExpectedSurvivorID{fields=append(fields,"expected_survivor_id")}
	if !sameStrings(a.Labels,b.Labels){fields=append(fields,"labels")}
	return fields
}

// BuildGoldDataset accepts unanimous independent annotations or an explicit
// adjudication for every disputed case. It never silently chooses an annotator.
func BuildGoldDataset(version string, source Dataset, annotations []Annotation, adjudications []Adjudication) (Dataset,error) {
	if strings.TrimSpace(version)==""{return Dataset{},fmt.Errorf("gold dataset version is required")}
	if err:=ValidateAnnotations(source,annotations);err!=nil{return Dataset{},err}
	reviews,err:=ReviewAnnotations(source,annotations);if err!=nil{return Dataset{},err}
	adjudicated:=map[string]Adjudication{}
	for _,a:=range adjudications{
		if a.CaseID==""||a.AdjudicatorID==""||a.Rationale==""||a.DecidedAt.IsZero(){return Dataset{},fmt.Errorf("adjudication requires case ID, adjudicator, rationale, and timestamp")}
		if _,ok:=adjudicated[a.CaseID];ok{return Dataset{},fmt.Errorf("duplicate adjudication for case %q",a.CaseID)}
		if a.Final.ID!=a.CaseID{return Dataset{},fmt.Errorf("adjudication case ID mismatch for %q",a.CaseID)}
		if err:=validateCase(a.Final);err!=nil{return Dataset{},err}
		adjudicated[a.CaseID]=a
	}
	gold:=Dataset{Version:version,Cases:make([]Case,0,len(source.Cases))}
	for i,review:=range reviews{
		pair:=[]Annotation{};for _,a:=range annotations{if a.CaseID==review.CaseID{pair=append(pair,a)}}
		if review.Agreed{
			a:=pair[0];gold.Cases=append(gold.Cases,Case{ID:a.CaseID,Description:source.Cases[i].Description,ExpectedAction:a.ExpectedAction,ExpectedTargetIDs:append([]string(nil),a.ExpectedTargetIDs...),ExpectedSurvivorID:a.ExpectedSurvivorID,Labels:append([]string(nil),a.Labels...)})
			if _,ok:=adjudicated[review.CaseID];ok{return Dataset{},fmt.Errorf("unnecessary adjudication supplied for agreed case %q",review.CaseID)}
			continue
		}
		a,ok:=adjudicated[review.CaseID];if !ok{return Dataset{},fmt.Errorf("case %q has unresolved annotation disagreement",review.CaseID)}
		gold.Cases=append(gold.Cases,a.Final)
	}
	for id:=range adjudicated{found:=false;for _,r:=range reviews{if r.CaseID==id{found=true;break}};if !found{return Dataset{},fmt.Errorf("adjudication references unknown case %q",id)}}
	if _,err:=ValidateDataset(gold);err!=nil{return Dataset{},fmt.Errorf("invalid gold dataset: %w",err)}
	return gold,nil
}

// MarshalAnnotations emits stable JSONL records suitable for local archival.
func MarshalAnnotations(annotations []Annotation) ([]byte,error) {
	out:=make([]byte,0,len(annotations)*256)
	for _,a:=range annotations{b,err:=json.Marshal(a);if err!=nil{return nil,err};out=append(out,b...);out=append(out,'\n')}
	return out,nil
}
