package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeTinyDataset(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ds := filepath.Join(dir, "locomo.json")
	content := `[{"sample_id":"conv-tiny","conversation":{"speaker_a":"Alice","speaker_b":"Bob","session_1_date_time":"1:00 pm on 8 May 2023","session_1":[{"speaker":"Alice","dia_id":"D1:1","text":"I went to the support group today."},{"speaker":"Bob","dia_id":"D1:2","text":"That is lovely."}]},"qa":[{"question":"Where did Alice go today?","answer":"support group","evidence":["D1:1"],"category":4,"adversarial_answer":""}]}]`
	if err := os.WriteFile(ds, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestRunExplainFindsGoldEvidence(t *testing.T) {
	ds := writeTinyDataset(t)
	if err := runExplain(context.Background(), ds, "", "Where did Alice go today?", 10, 50, "", "", "", false, nil); err != nil {
		t.Fatal(err)
	}
	if err := runExplain(context.Background(), ds, "", "Where did Alice go today?", 10, 50, "", "", "", true, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRunExplainRejectsUnknownQuestion(t *testing.T) {
	ds := writeTinyDataset(t)
	if err := runExplain(context.Background(), ds, "", "no such question", 10, 50, "", "", "", false, nil); err == nil {
		t.Fatal("unknown question must error")
	}
}

type fakeQA struct{ answer, judge string }

func (f fakeQA) Answer(_ context.Context, _ string, _ []string) (string, error) { return f.answer, nil }
func (f fakeQA) Judge(_ context.Context, _, _, _ string) (bool, error)          { return f.judge == "yes", nil }

func TestRunExplainWithQA(t *testing.T) {
	ds := writeTinyDataset(t)
	if err := runExplain(context.Background(), ds, "", "Where did Alice go today?", 10, 50, "", "", "", true, fakeQA{answer: "support group", judge: "yes"}); err != nil {
		t.Fatal(err)
	}
}
