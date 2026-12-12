package evaluation

import (
	"strings"
	"testing"
)

func fixtureDataset() Dataset {
	return Dataset{Version:"retrieval-v1",Cases:[]Case{
		{ID:"q1",Query:"where did I save the API design?",RelevantMemoryIDs:[]string{"mem-a","mem-b"}},
		{ID:"q2",Query:"which database did I choose?",RelevantMemoryIDs:[]string{"mem-c"}},
	}}
}

func TestEvaluateRankedRetrievalMetrics(t *testing.T) {
	dataset:=fixtureDataset()
	predictions:=[]Prediction{
		{CaseID:"q1",RankedMemoryIDs:[]string{"mem-x","mem-a","mem-b"}},
		{CaseID:"q2",RankedMemoryIDs:[]string{"mem-c"}},
	}
	got,err:=Evaluate(dataset,predictions,[]int{1,2})
	if err!=nil { t.Fatal(err) }
	if got.Queries!=2 { t.Fatalf("queries=%d, want 2",got.Queries) }
	if got.MRR!=0.75 { t.Fatalf("MRR=%f, want 0.75",got.MRR) }
	if got.AtK[0].Precision!=0.5 || got.AtK[0].Recall!=0.5 || got.AtK[0].HitRate!=0.5 {
		t.Fatalf("unexpected @1 metrics: %+v",got.AtK[0])
	}
	if got.AtK[1].Precision!=0.5 || got.AtK[1].Recall!=0.75 || got.AtK[1].HitRate!=1 {
		t.Fatalf("unexpected @2 metrics: %+v",got.AtK[1])
	}
	if got.AtK[1].NDCG<=got.AtK[0].NDCG || got.AtK[1].NDCG>=1 {
		t.Fatalf("unexpected NDCG progression: @1=%f @2=%f",got.AtK[0].NDCG,got.AtK[1].NDCG)
	}
}

func TestBuildReportPreservesDatasetProvenance(t *testing.T) {
	report,err:=BuildReport(fixtureDataset(),[]Prediction{
		{CaseID:"q1",RankedMemoryIDs:[]string{"mem-a"}},
		{CaseID:"q2",RankedMemoryIDs:[]string{"mem-c"}},
	},DatasetKindHumanCurated,[]int{1,5})
	if err!=nil { t.Fatal(err) }
	if report.DatasetKind!=DatasetKindHumanCurated || report.DatasetVersion!="retrieval-v1" || report.DatasetFingerprint=="" {
		t.Fatalf("incomplete report provenance: %+v",report)
	}
	if _,err:=BuildReport(fixtureDataset(),nil,DatasetKind("unknown"),[]int{1});err==nil { t.Fatal("expected invalid dataset kind to fail") }
}

func TestDatasetFingerprintIgnoresCaseAndRelevantIDOrder(t *testing.T) {
	a:=fixtureDataset()
	b:=Dataset{Version:a.Version,Cases:[]Case{
		{ID:"q2",Query:"which database did I choose?",RelevantMemoryIDs:[]string{"mem-c"}},
		{ID:"q1",Query:"where did I save the API design?",RelevantMemoryIDs:[]string{"mem-b","mem-a"}},
	}}
	fa,err:=DatasetFingerprint(a);if err!=nil { t.Fatal(err) }
	fb,err:=DatasetFingerprint(b);if err!=nil { t.Fatal(err) }
	if fa!=fb { t.Fatalf("fingerprints differ: %s != %s",fa,fb) }
}

func TestEvaluateRejectsInvalidPredictionsAndCutoffs(t *testing.T) {
	d:=fixtureDataset()
	cases:=[]struct{name string;predictions []Prediction;cutoffs []int}{
		{"missing prediction",[]Prediction{{CaseID:"q1"}},[]int{1}},
		{"duplicate case",[]Prediction{{CaseID:"q1"},{CaseID:"q1"},{CaseID:"q2"}},[]int{1}},
		{"unknown case",[]Prediction{{CaseID:"q1"},{CaseID:"q2"},{CaseID:"q3"}},[]int{1}},
		{"duplicate ranked ID",[]Prediction{{CaseID:"q1",RankedMemoryIDs:[]string{"x","x"}},{CaseID:"q2"}},[]int{1}},
		{"zero cutoff",[]Prediction{{CaseID:"q1"},{CaseID:"q2"}},[]int{0}},
		{"duplicate cutoff",[]Prediction{{CaseID:"q1"},{CaseID:"q2"}},[]int{1,1}},
	}
	for _,tc:=range cases { t.Run(tc.name,func(t *testing.T){if _,err:=Evaluate(d,tc.predictions,tc.cutoffs);err==nil{t.Fatal("expected validation error")}}) }
}

func TestLoadDatasetAndPredictionsJSONL(t *testing.T) {
	dataset,err:=LoadJSONL(strings.NewReader("{\"version\":\"v1\",\"case\":{\"id\":\"q1\",\"query\":\"find the design\",\"relevant_memory_ids\":[\"m1\"]}}\n"))
	if err!=nil { t.Fatal(err) }
	if dataset.Version!="v1" || len(dataset.Cases)!=1 { t.Fatalf("unexpected dataset: %+v",dataset) }
	predictions,err:=LoadPredictionsJSONL(strings.NewReader("{\"case_id\":\"q1\",\"ranked_memory_ids\":[\"m1\",\"m2\"]}\n"))
	if err!=nil { t.Fatal(err) }
	if len(predictions)!=1 || len(predictions[0].RankedMemoryIDs)!=2 { t.Fatalf("unexpected predictions: %+v",predictions) }
}
