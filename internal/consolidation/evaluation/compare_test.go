package evaluation

import (
	"testing"

	consolidation "hippora/internal/consolidation/domain"
)

func ptr(v float64) *float64 { return &v }

func TestCompareReportsDetectsRegressionsByMetricDirection(t *testing.T) {
	d := Dataset{Version:"v1",Cases:[]Case{
		{ID:"a",Description:"create",ExpectedAction:consolidation.ActionCreate},
		{ID:"b",Description:"noop",ExpectedAction:consolidation.ActionNoop},
		{ID:"c",Description:"merge",ExpectedAction:consolidation.ActionMerge,ExpectedTargetIDs:[]string{"x","y"},ExpectedSurvivorID:"x"},
	}}
	basePred := []Prediction{
		{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.1},
		{CaseID:"b",Action:consolidation.ActionNoop,Confidence:.1},
		{CaseID:"c",Action:consolidation.ActionMerge,TargetIDs:[]string{"x","y"},SurvivorID:"x",Confidence:.1},
	}
	candidatePred := []Prediction{
		{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.99},
		{CaseID:"b",Action:consolidation.ActionCreate,Confidence:.1},
		{CaseID:"c",Action:consolidation.ActionMerge,TargetIDs:[]string{"x","y"},SurvivorID:"y",Confidence:.99},
	}
	base,err:=BuildReport(d,basePred,Experiment{},10);if err!=nil{t.Fatal(err)}
	candidate,err:=BuildReport(d,candidatePred,Experiment{},10);if err!=nil{t.Fatal(err)}
	got,err:=CompareReports(base,candidate);if err!=nil{t.Fatal(err)}
	if !got.Metrics["action_accuracy"].Regression { t.Fatal("action accuracy regression not detected") }
	if !got.Metrics["survivor_selection_accuracy"].Regression { t.Fatal("survivor regression not detected") }
	if !got.Metrics["mutation_false_positives"].Regression { t.Fatal("mutation FP regression not detected") }
	if got.Metrics["confidence_brier_score"].Regression { t.Fatal("lower Brier score must not be a regression") }
}

func TestCompareReportsRejectsDifferentDatasetFingerprintOrBins(t *testing.T) {
	d1:=Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	d2:=Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"different case semantics",ExpectedAction:consolidation.ActionConflict}}}
	p1:=[]Prediction{{CaseID:"a",Action:consolidation.ActionNoop,Confidence:.8}}
	p2:=[]Prediction{{CaseID:"a",Action:consolidation.ActionConflict,Confidence:.8}}
	a,err:=BuildReport(d1,p1,Experiment{},10);if err!=nil{t.Fatal(err)}
	b,err:=BuildReport(d2,p2,Experiment{},10);if err!=nil{t.Fatal(err)}
	if _,err:=CompareReports(a,b);err==nil{t.Fatal("expected dataset fingerprint mismatch")}
	b,err=BuildReport(d1,p1,Experiment{},5);if err!=nil{t.Fatal(err)}
	if _,err:=CompareReports(a,b);err==nil{t.Fatal("expected calibration bin mismatch")}
}

func TestEvaluateQualityGates(t *testing.T) {
	m:=Metrics{ActionAccuracy:.8,TargetSelectionAccuracy:.9,SurvivorSelectionAccuracy:.5,SurvivorSamples:2,MutationFalsePositives:2,MutationFalseNegatives:1,ConfidenceBrierScore:.2,ConfidenceECE:.1}
	failures:=EvaluateQualityGates(m,QualityGates{
		MinActionAccuracy:ptr(.85),MinTargetSelectionAccuracy:ptr(.8),
		MinSurvivorSelectionAccuracy:ptr(.6),MaxMutationFalsePositives:ptr(1),
		MaxMutationFalseNegatives:ptr(1),MaxConfidenceBrierScore:ptr(.25),MaxConfidenceECE:ptr(.2),
	})
	if len(failures)!=3 { t.Fatalf("expected 3 gate failures, got %+v",failures) }
}

func TestSurvivorGateFailsWithoutSurvivorSamples(t *testing.T) {
	m:=Metrics{Total:1,ActionAccuracy:1,TargetSelectionAccuracy:1}
	failures:=EvaluateQualityGates(m,QualityGates{MinSurvivorSelectionAccuracy:ptr(.9)})
	if len(failures)!=1 || failures[0].Metric!="survivor_selection_accuracy" { t.Fatalf("expected missing survivor sample gate failure, got %+v",failures) }
}

func TestCompareReportsOmitsSurvivorMetricWhenNotApplicable(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{{ID:"n",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	p:=[]Prediction{{CaseID:"n",Action:consolidation.ActionNoop,Confidence:1}}
	a,err:=BuildReport(d,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	b,err:=BuildReport(d,p,Experiment{},10);if err!=nil{t.Fatal(err)}
	got,err:=CompareReports(a,b);if err!=nil{t.Fatal(err)}
	if _,ok:=got.Metrics["survivor_selection_accuracy"];ok{t.Fatal("survivor comparison must be omitted without survivor samples")}
}

func TestCompareReportsRejectsDifferentDatasetKinds(t *testing.T) {
	d := Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	predictions := []Prediction{{CaseID:"a",Action:consolidation.ActionNoop,Confidence:.9}}
	synthetic,err:=BuildReport(d,predictions,Experiment{},10)
	if err!=nil { t.Fatal(err) }
	curated:=synthetic
	curated.DatasetKind=DatasetKindHumanCurated
	if _,err:=CompareReports(synthetic,curated);err==nil { t.Fatal("expected cross-kind comparison to be rejected") }
}

func TestCompareReportsRejectsMissingDatasetKind(t *testing.T) {
	d := Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	predictions := []Prediction{{CaseID:"a",Action:consolidation.ActionNoop,Confidence:.9}}
	report,err:=BuildReport(d,predictions,Experiment{},10)
	if err!=nil { t.Fatal(err) }
	report.DatasetKind=""
	if _,err:=CompareReports(report,report);err==nil { t.Fatal("expected missing dataset kind to be rejected") }
}

func TestBuildReportWithDatasetKind(t *testing.T) {
	d:=Dataset{Version:"v1",Cases:[]Case{{ID:"a",Description:"noop",ExpectedAction:consolidation.ActionNoop}}}
	predictions:=[]Prediction{{CaseID:"a",Action:consolidation.ActionNoop,Confidence:.9}}
	report,err:=BuildReportWithDatasetKind(d,predictions,Experiment{},10,DatasetKindHumanCurated)
	if err!=nil { t.Fatal(err) }
	if report.DatasetKind!=DatasetKindHumanCurated { t.Fatalf("unexpected dataset kind: %q",report.DatasetKind) }
	if _,err:=BuildReportWithDatasetKind(d,predictions,Experiment{},10,DatasetKind("unknown"));err==nil { t.Fatal("expected invalid dataset kind to fail") }
}
