package extractionquality

import (
	"strings"
	"testing"
)

func testDataset() Dataset {
	return Dataset{Version: "extraction-quality-v1", Cases: []DatasetCase{
		{ID: "e1", Event: "The service uses SQLite WAL.", Gold: []GoldCandidate{
			{Type: "project_fact", Content: "The service uses SQLite WAL."},
			{Type: "decision", Content: "Use SQLite for local storage."},
		}},
		{ID: "e2", Event: "We decided to use Go 1.27.", Gold: []GoldCandidate{{Type: "decision", Content: "Use Go 1.27."}}},
	}}
}

func TestEvaluatePerfectPredictions(t *testing.T) {
	preds := []Prediction{
		{CaseID: "e1", Candidates: []GoldCandidate{{Type: "project_fact", Content: "The service uses SQLite WAL."}, {Type: "decision", Content: "Use SQLite for local storage."}}},
		{CaseID: "e2", Candidates: []GoldCandidate{{Type: "decision", Content: "Use Go 1.27."}}},
	}
	m, err := Evaluate(testDataset(), preds)
	if err != nil {
		t.Fatal(err)
	}
	if m.Cases != 2 || m.Matched != 3 || m.Hallucinated != 0 || m.Omitted != 0 {
		t.Fatalf("m = %+v", m)
	}
	if m.Precision != 1 || m.Recall != 1 || m.F1 != 1 || m.TypeAccuracy != 1 {
		t.Fatalf("m = %+v", m)
	}
}

func TestEvaluateHallucinationAndOmissionAndWrongType(t *testing.T) {
	preds := []Prediction{
		{CaseID: "e1", Candidates: []GoldCandidate{
			{Type: "decision", Content: "the service uses sqlite wal"}, // matched but wrong type
			{Type: "project_fact", Content: "A hallucinated claim."},
		}},
		{CaseID: "e2", Candidates: []GoldCandidate{{Type: "decision", Content: "Use Go 1.27."}}},
	}
	m, err := Evaluate(testDataset(), preds)
	if err != nil {
		t.Fatal(err)
	}
	if m.Matched != 2 || m.Hallucinated != 1 || m.Omitted != 1 {
		t.Fatalf("m = %+v", m)
	}
	if m.WrongType != 1 {
		t.Fatalf("wrong type = %d, want 1", m.WrongType)
	}
	if m.Precision <= 0 || m.Precision >= 1 || m.Recall <= 0 || m.Recall >= 1 {
		t.Fatalf("m = %+v", m)
	}
	wantP := 2.0 / 3.0
	if m.Precision != wantP {
		t.Fatalf("precision=%v want %v", m.Precision, wantP)
	}
	if m.HallucinationRate != 1.0/3.0 || m.OmissionRate != 1.0/3.0 {
		t.Fatalf("rates = %+v", m)
	}
}

func TestLoadDatasetParsesJSONLAndRejectsInvalid(t *testing.T) {
	raw := `{"id":"e1","event":"x","gold":[{"type":"decision","content":"Use Go."}]}
{"id":"e2","event":"y","gold":[{"content":"Use SQLite."}]}
`
	d, err := LoadDataset(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Cases) != 2 || d.Cases[0].ID != "e1" || d.Version == "" {
		t.Fatalf("dataset = %+v", d)
	}
	if _, err := LoadDataset(strings.NewReader(`{"id":"","event":"x","gold":[{"content":"c"}]}`)); err == nil {
		t.Fatal("empty id must fail")
	}
	if _, err := LoadDataset(strings.NewReader(`{"id":"e1","event":"x","gold":[]}`)); err == nil {
		t.Fatal("empty gold must fail")
	}
}

func TestEvaluateRejectsUnknownCaseAndMissingPrediction(t *testing.T) {
	if _, err := Evaluate(testDataset(), []Prediction{{CaseID: "nope", Candidates: nil}}); err == nil {
		t.Fatal("unknown case must fail")
	}
	if _, err := Evaluate(testDataset(), []Prediction{{CaseID: "e1", Candidates: nil}}); err == nil {
		t.Fatal("missing prediction case must fail")
	}
}
