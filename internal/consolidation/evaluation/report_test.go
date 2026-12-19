package evaluation

import (
	"bytes"
	"strings"
	"testing"

	consolidation "hippora/internal/consolidation/domain"
)

func TestBuildReportGroupsActionsLabelsAndFailures(t *testing.T) {
	d := Dataset{Version:"test-v1",Cases:[]Case{
		{ID:"a",Description:"new",ExpectedAction:consolidation.ActionCreate,Labels:[]string{"novel","write"}},
		{ID:"b",Description:"duplicate",ExpectedAction:consolidation.ActionNoop,Labels:[]string{"duplicate","no-write"}},
		{ID:"c",Description:"merge",ExpectedAction:consolidation.ActionMerge,ExpectedTargetIDs:[]string{"m1","m2"},ExpectedSurvivorID:"m1",Labels:[]string{"dedupe"}},
	}}
	p := []Prediction{
		{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.9},
		{CaseID:"b",Action:consolidation.ActionCreate,Confidence:.8},
		{CaseID:"c",Action:consolidation.ActionMerge,TargetIDs:[]string{"m2","m1"},SurvivorID:"m2",Confidence:.6},
	}
	r,err:=BuildReport(d,p,Experiment{ModelVersion:"fake-1",PromptVersion:"p1"},5)
	if err!=nil{t.Fatal(err)}
	if r.Overall.ActionCorrect!=2 || len(r.Failures)!=2 { t.Fatalf("unexpected report: %+v",r) }
	if r.ByExpectedAction["noop"].Metrics.MutationFalsePositives!=1 { t.Fatalf("expected noop false positive slice: %+v",r.ByExpectedAction) }
	if r.ByLabel["dedupe"].Metrics.SurvivorSelectionAccuracy!=0 { t.Fatalf("expected survivor mismatch: %+v",r.ByLabel["dedupe"]) }
	var md bytes.Buffer
	if err:=RenderMarkdown(&md,r);err!=nil{t.Fatal(err)}
	for _,want:=range []string{"By expected action","By label","Error cases (2)","fake-1"}{if !strings.Contains(md.String(),want){t.Fatalf("markdown report missing %q",want)}}
}

func TestLoadPredictionsJSONL(t *testing.T) {
	got,err:=LoadPredictionsJSONL(strings.NewReader("{\"case_id\":\"x\",\"action\":\"noop\",\"confidence\":0.7}\n"))
	if err!=nil{t.Fatal(err)}
	if len(got)!=1 || got[0].CaseID!="x"{t.Fatalf("unexpected predictions: %+v",got)}
	if _,err:=LoadPredictionsJSONL(strings.NewReader(""));err==nil{t.Fatal("expected empty predictions error")}
}

func TestBuildReportRejectsDatasetVersionMismatch(t *testing.T) {
	d:=Dataset{Version:"v2",Cases:[]Case{{ID:"x",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	p:=[]Prediction{{CaseID:"x",Action:consolidation.ActionNoop,Confidence:1}}
	if _,err:=BuildReport(d,p,Experiment{DatasetVersion:"v1"},10);err==nil{t.Fatal("expected version mismatch")}
}
