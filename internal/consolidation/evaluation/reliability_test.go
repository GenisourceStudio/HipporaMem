package evaluation

import (
	"testing"
	"time"
)

func TestAnalyzeAnnotationReliability(t *testing.T) {
	d,a:=annotationFixture()
	r,err:=AnalyzeAnnotationReliability(d,a);if err!=nil{t.Fatal(err)}
	if r.TotalCases!=len(d.Cases)||r.AnnotatorCount!=2||r.ActionAgreement>=1 { t.Fatalf("unexpected reliability: %+v",r) }
	if r.ActionCohensKappa==nil && r.ActionKappaUndefinedReason=="" { t.Fatalf("expected kappa or reason: %+v",r) }
	if r.DisagreementCounts["expected_action"]!=1 { t.Fatalf("unexpected disagreement counts: %+v",r.DisagreementCounts) }
}

func TestBuildAndVerifyGoldRelease(t *testing.T) {
	d,a:=annotationFixture()
	adj:=Adjudication{CaseID:"b",AdjudicatorID:"senior",Final:Case{ID:"b",Description:d.Cases[1].Description,ExpectedAction:d.Cases[1].ExpectedAction,ExpectedTargetIDs:d.Cases[1].ExpectedTargetIDs,Labels:d.Cases[1].Labels},Rationale:"Reviewed source evidence.",DecidedAt:time.Date(2026,12,11,0,0,0,0,time.UTC)}
	r,err:=BuildGoldRelease("gold-v1",d,a,[]Adjudication{adj},time.Date(2026,12,11,1,0,0,0,time.FixedZone("UTC+8",8*3600)))
	if err!=nil{t.Fatal(err)}
	if r.Manifest.Kind!=DatasetKindHumanCurated||r.Manifest.ReleasedAt.Location()!=time.UTC { t.Fatalf("unexpected manifest: %+v",r.Manifest) }
	if err:=VerifyGoldRelease(r);err!=nil{t.Fatal(err)}
	r.Dataset.Cases[0].Description="tampered"
	if err:=VerifyGoldRelease(r);err==nil{t.Fatal("expected tamper detection")}
}

func TestCohensKappaUndefinedAndPerfect(t *testing.T) {
	k,reason:=cohensKappa([]string{"a","a","a","a"})
	if reason!=""||k!=1 { t.Fatalf("perfect agreement should be kappa=1, got %v %q",k,reason) }
	_,reason=cohensKappa([]string{"a","a","a","b"})
	if reason=="" { t.Fatal("expected undefined kappa for zero denominator") }
}
