package eval

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadLoCoMoParsesSample(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "locomo10.json")

	sample := `[
  {
    "sample_id": "conv-test",
    "conversation": {
      "speaker_a": "Alice",
      "speaker_b": "Bob",
      "session_1_date_time": "2022-12-10",
      "session_1": [
        {"speaker": "Alice", "dia_id": "D1:1", "text": "hi"},
        {"speaker": "Bob", "dia_id": "D1:2", "text": "hello"}
      ],
      "session_2_date_time": "2022-12-11",
      "session_2": [
        {"speaker": "Alice", "dia_id": "D2:1", "text": "bye"}
      ],
      "session_3_date_time": "2022-12-12",
      "session_3": []
    },
    "qa": [
      {"question": "q1", "answer": "a1", "evidence": ["D1:1"], "category": 4},
      {"question": "q2", "answer": "a2", "evidence": ["D1:1", "D2:1"], "category": 1},
      {"question": "q3", "adversarial_answer": "N/A", "evidence": [], "category": 5}
    ]
  }
]`
	if err := os.WriteFile(path, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}

	convs, err := LoadLoCoMo(path, false)
	if err != nil {
		t.Fatalf("LoadLoCoMo: %v", err)
	}
	if len(convs) != 1 {
		t.Fatalf("want 1 conversation, got %d", len(convs))
	}
	c := convs[0]

	if c.SampleID != "conv-test" {
		t.Errorf("SampleID = %q", c.SampleID)
	}
	if c.SpeakerA != "Alice" || c.SpeakerB != "Bob" {
		t.Errorf("speakers = %q/%q", c.SpeakerA, c.SpeakerB)
	}

	// Empty session_3 must be skipped; sessions 1 and 2 retained.
	if len(c.Sessions) != 2 {
		t.Fatalf("want 2 non-empty sessions, got %d", len(c.Sessions))
	}
	if c.Sessions[0].Num != 1 || c.Sessions[0].DateTime != "2022-12-10" {
		t.Errorf("session 0 = %+v", c.Sessions[0])
	}
	if c.Sessions[1].Num != 2 || c.Sessions[1].DateTime != "2022-12-11" {
		t.Errorf("session 1 = %+v", c.Sessions[1])
	}
	if len(c.Sessions[0].Turns) != 2 || c.Sessions[0].Turns[1].DiaID != "D1:2" {
		t.Errorf("session 0 turns = %+v", c.Sessions[0].Turns)
	}

	// Category 5 dropped by default; 2 QA pairs remain.
	if len(c.QA) != 2 {
		t.Fatalf("want 2 QA (cat5 dropped), got %d", len(c.QA))
	}
	if c.QA[0].Category != 4 || c.QA[0].Answer != "a1" {
		t.Errorf("QA[0] = %+v", c.QA[0])
	}
	if c.QA[1].Category != 1 || len(c.QA[1].Evidence) != 2 {
		t.Errorf("QA[1] = %+v", c.QA[1])
	}
}

func TestLoadLoCoMoIncludeAdversarial(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "locomo10.json")
	sample := `[
  {
    "sample_id": "conv-a",
    "conversation": {
      "speaker_a": "A", "speaker_b": "B",
      "session_1": [{"speaker": "A", "dia_id": "D1:1", "text": "x"}]
    },
    "qa": [
      {"question": "q1", "answer": "a1", "category": 4},
      {"question": "q2", "adversarial_answer": "N/A", "category": 5}
    ]
  }
]`
	if err := os.WriteFile(path, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}

	convs, err := LoadLoCoMo(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(convs[0].QA) != 2 {
		t.Fatalf("includeAdversarial: want 2 QA, got %d", len(convs[0].QA))
	}
	// Adversarial answer should be resolved from adversarial_answer.
	if convs[0].QA[1].Answer != "N/A" {
		t.Errorf("adversarial answer = %q", convs[0].QA[1].Answer)
	}
}

// TestLoadLoCoMoRealDataset validates the loader against the shipped dataset
// (data/locomo/locomo10.json) and asserts the statistics documented in docs 18
// §3.3. It is skipped when the file is absent (it is gitignored, not committed).
func TestLoadLoCoMoRealDataset(t *testing.T) {
	// go test runs with cwd = package dir (internal/eval), so the dataset is
	// two levels up. Try both a repo-relative path and an explicit fallback.
	candidates := []string{
		"../../data/locomo/locomo10.json",
		"data/locomo/locomo10.json",
	}
	rel := ""
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			rel = c
			break
		}
	}
	if rel == "" {
		t.Skip("dataset not present (data/locomo/locomo10.json is gitignored)")
	}

	convs, err := LoadLoCoMo(rel, false)
	if err != nil {
		t.Fatalf("LoadLoCoMo: %v", err)
	}

	if len(convs) != 10 {
		t.Fatalf("want 10 conversations, got %d", len(convs))
	}

	var sessions, turns, qa int
	catCount := map[int]int{}
	for _, c := range convs {
		sessions += len(c.Sessions)
		for _, s := range c.Sessions {
			turns += len(s.Turns)
		}
		for _, q := range c.QA {
			qa++
			catCount[q.Category]++
		}
	}

	if sessions != 272 {
		t.Errorf("sessions = %d, want 272", sessions)
	}
	if turns != 5882 {
		t.Errorf("turns = %d, want 5882", turns)
	}
	if qa != 1540 {
		t.Errorf("qa (cat 1-4) = %d, want 1540", qa)
	}
	if catCount[LoCoMoCatMultiHop] != 282 ||
		catCount[LoCoMoCatTemporal] != 321 ||
		catCount[LoCoMoCatOpenDomain] != 96 ||
		catCount[LoCoMoCatSingleHop] != 841 {
		t.Errorf("category counts = %v, want {1:282 2:321 3:96 4:841}", catCount)
	}
}
