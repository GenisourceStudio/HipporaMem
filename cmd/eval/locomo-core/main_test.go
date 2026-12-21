package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunFTSOnlyOnTinyDatasetReturnsReport(t *testing.T) {
	dir := t.TempDir()
	ds := filepath.Join(dir, "locomo.json")
	// Minimal one-conversation LoCoMo JSON the loader accepts (session + QA).
	content := `[{"sample_id":"conv-tiny","conversation":{"speaker_a":"Alice","speaker_b":"Bob","session_1_date_time":"1:00 pm on 8 May 2023","session_1":[{"speaker":"Alice","dia_id":"D1:1","text":"I went to the support group today."},{"speaker":"Bob","dia_id":"D1:2","text":"That is lovely."}]},"qa":[{"question":"Where did Alice go today?","answer":"support group","evidence":["D1:1"],"category":4,"adversarial_answer":""}]}]`
	if err := os.WriteFile(ds, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := run(context.Background(), ds, "", 10, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.TopK != 10 || len(rep.Samples) != 1 || rep.Samples[0].SampleID != "conv-tiny" {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if rep.Overall.Questions != 1 || rep.Overall.EvidenceTotal != 1 || rep.Overall.EvidenceHit != 1 {
		t.Fatalf("overall = %+v, want 1/1 evidence hit (FTS route)", rep.Overall)
	}
}

func TestRunRejectsUnsupportedVectorProvider(t *testing.T) {
	if _, err := run(context.Background(), "data/locomo/locomo10.json", "", 10, "bogus", "", ""); err == nil {
		t.Fatal("unsupported vector provider must fail")
	}
}
