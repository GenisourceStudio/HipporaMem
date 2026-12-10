package evaluation

import (
	"testing"
	"time"
	consolidation "hippora/internal/consolidation/domain"
)

func annotationFixture() (Dataset,[]Annotation) {
	d:=governanceFixture()
	at:=time.Date(2026,12,10,12,0,0,0,time.UTC)
	var all []Annotation
	for _,c:=range d.Cases{
		a:=Annotation{CaseID:c.ID,AnnotatorID:"annotator-a",ExpectedAction:c.ExpectedAction,ExpectedTargetIDs:c.ExpectedTargetIDs,ExpectedSurvivorID:c.ExpectedSurvivorID,Labels:c.Labels,AnnotatedAt:at}
		b:=a;b.AnnotatorID="annotator-b"
		if c.ID=="b"{b.ExpectedAction=consolidation.ActionNoop;b.ExpectedTargetIDs=nil}
		all=append(all,a,b)
	}
	return d,all
}

func TestReviewAnnotationsFindsDisagreements(t *testing.T){
	d,a:=annotationFixture();reviews,err:=ReviewAnnotations(d,a);if err!=nil{t.Fatal(err)}
	if len(reviews)!=len(d.Cases)||reviews[1].Agreed||reviews[1].Disagreement==nil{t.Fatalf("expected disagreement: %+v",reviews)}
}

func TestBuildGoldDatasetRequiresAdjudication(t *testing.T){
	d,a:=annotationFixture()
	if _,err:=BuildGoldDataset("gold-v1",d,a,nil);err==nil{t.Fatal("expected unresolved disagreement error")}
	final:=Case{ID:"b",Description:d.Cases[1].Description,ExpectedAction:consolidation.ActionUpdate,ExpectedTargetIDs:[]string{"m1"},Labels:[]string{"update"}}
	adj:=Adjudication{CaseID:"b",AdjudicatorID:"senior-reviewer",Final:final,Rationale:"Evidence supports updating the existing memory.",DecidedAt:time.Now().UTC()}
	gold,err:=BuildGoldDataset("gold-v1",d,a,[]Adjudication{adj});if err!=nil{t.Fatal(err)}
	if gold.Version!="gold-v1"||len(gold.Cases)!=len(d.Cases)||gold.Cases[1].ExpectedAction!=consolidation.ActionUpdate{t.Fatalf("unexpected gold: %+v",gold)}
}

func TestValidateAnnotationsRejectsDuplicateAndMissingAnnotators(t *testing.T){
	d,a:=annotationFixture()
	if err:=ValidateAnnotations(d,a[:len(a)-1]);err==nil{t.Fatal("expected missing annotation error")}
	a[1].AnnotatorID=a[0].AnnotatorID
	if err:=ValidateAnnotations(d,a);err==nil{t.Fatal("expected duplicate annotator error")}
}

func TestBuildGoldDatasetRejectsExtraneousAdjudication(t *testing.T){
	d,a:=annotationFixture()
	adj:=Adjudication{CaseID:"a",AdjudicatorID:"reviewer",Final:d.Cases[0],Rationale:"not needed",DecidedAt:time.Now().UTC()}
	if _,err:=BuildGoldDataset("gold-v1",d,a,[]Adjudication{adj});err==nil{t.Fatal("expected unnecessary adjudication error")}
}
