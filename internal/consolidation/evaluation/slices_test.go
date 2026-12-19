package evaluation

import (
	"testing"

	consolidation "hippora/internal/consolidation/domain"
)

func TestEvaluateSliceQualityGates(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{
		{ID:"c1",Description:"create",ExpectedAction:consolidation.ActionCreate,Labels:[]string{"new"}},
		{ID:"c2",Description:"noop",ExpectedAction:consolidation.ActionNoop,Labels:[]string{"duplicate"}},
	}}
	p:=[]Prediction{
		{CaseID:"c1",Action:consolidation.ActionNoop,Confidence:.7},
		{CaseID:"c2",Action:consolidation.ActionNoop,Confidence:.8},
	}
	r,err:=BuildReport(d,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	failures,err:=EvaluateSliceQualityGates(r,SliceQualityGateConfig{
		ByExpectedAction:map[string]QualityGates{"create":{MinActionAccuracy:ptr(1)}},
		ByLabel:map[string]QualityGates{"new":{MinActionAccuracy:ptr(.9)}},
	})
	if err!=nil{t.Fatal(err)}
	if len(failures)!=2 {t.Fatalf("expected two slice gate failures, got %+v",failures)}
}

func TestEvaluateSliceQualityGatesRejectsUnknownSlice(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{{ID:"c",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	p:=[]Prediction{{CaseID:"c",Action:consolidation.ActionNoop,Confidence:1}}
	r,err:=BuildReport(d,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	_,err=EvaluateSliceQualityGates(r,SliceQualityGateConfig{ByLabel:map[string]QualityGates{"typo":{MinActionAccuracy:ptr(.9)}}})
	if err==nil{t.Fatal("expected unknown label error")}
}
