package evaluation

import (
	"testing"

	consolidation "hippora/internal/consolidation/domain"
)

func TestSummarizeRepeatedReports(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{
		{ID:"a",Description:"create",ExpectedAction:consolidation.ActionCreate},
		{ID:"b",Description:"noop",ExpectedAction:consolidation.ActionNoop},
	}}
	predictions:=[][]Prediction{
		{{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.9},{CaseID:"b",Action:consolidation.ActionNoop,Confidence:.9}},
		{{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.8},{CaseID:"b",Action:consolidation.ActionCreate,Confidence:.7}},
		{{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.9},{CaseID:"b",Action:consolidation.ActionNoop,Confidence:.8}},
	}
	var reports []Report
	for _,p:=range predictions { r,err:=BuildReport(d,p,Experiment{},10);if err!=nil{t.Fatal(err)};reports=append(reports,r) }
	got,err:=SummarizeRepeatedReports(reports);if err!=nil{t.Fatal(err)}
	m:=got.Metrics["action_accuracy"]
	if got.Runs!=3 || m.Samples!=3 || m.Mean<.8 || m.Mean>.9 || m.CI95Lower>m.Mean || m.CI95Upper<m.Mean {t.Fatalf("unexpected summary: %+v",got)}
	if _,err:=SummarizeRepeatedReports(reports[:1]);err==nil{t.Fatal("expected at least two runs error")}
}

func TestSummarizeRepeatedReportsRejectsDifferentDataset(t *testing.T) {
	d1:=Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	d2:=Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"different",ExpectedAction:consolidation.ActionNoop}}}
	p:=[]Prediction{{CaseID:"a",Action:consolidation.ActionNoop,Confidence:1}}
	a,err:=BuildReport(d1,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	b,err:=BuildReport(d2,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	if _,err:=SummarizeRepeatedReports([]Report{a,b});err==nil{t.Fatal("expected dataset mismatch")}
}

func TestRepeatedSummaryOmitsSurvivorMetricWhenNotApplicable(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{{ID:"n",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	p:=[]Prediction{{CaseID:"n",Action:consolidation.ActionNoop,Confidence:1}}
	r,err:=BuildReport(d,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	got,err:=SummarizeRepeatedReports([]Report{r,r});if err!=nil{t.Fatal(err)}
	if _,ok:=got.Metrics["survivor_selection_accuracy"];ok{t.Fatal("survivor metric must be omitted when no survivor samples exist")}
}

func TestSummarizeRepeatedReportsRejectsDifferentDatasetKinds(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	p:=[]Prediction{{CaseID:"a",Action:consolidation.ActionNoop,Confidence:.9}}
	synthetic,err:=BuildReport(d,p,Experiment{},10)
	if err!=nil { t.Fatal(err) }
	curated:=synthetic
	curated.DatasetKind=DatasetKindHumanCurated
	if _,err:=SummarizeRepeatedReports([]Report{synthetic,curated});err==nil { t.Fatal("expected mixed dataset kinds to be rejected") }
}
