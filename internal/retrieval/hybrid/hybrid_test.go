package hybrid

import (
	"math"
	"testing"
)

func TestBigramOverlapBoundedAndWhitespaceIgnored(t *testing.T) {
	got := BigramOverlap("灰度单笔上限", "灰度单笔上限为 500 美元")
	if got <= 0 || got > 1 {
		t.Fatalf("overlap = %v", got)
	}
	if BigramOverlap("", "anything") != 0 {
		t.Fatal("empty query must return 0")
	}
	if BigramOverlap("ab cd", "abcd") != 1 {
		t.Fatal("whitespace should be ignored")
	}
}

func TestScoreAndRank(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cands := []Candidate{{ID: "a", Content: "灰度单笔上限 500"}, {ID: "b", Content: "unrelated"}}
	scores := map[string]map[string]float64{
		"bge-m3":          {"a": 0.8, "b": 0.7},
		"qwen3-embedding": {"a": 0.6, "b": 0.7},
	}
	ids, err := Rank("灰度单笔上限", cands, scores, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "a" {
		t.Fatalf("top = %v", ids)
	}
	// without lexical bonus, b would edge out a: 0.7*0.8+0.3*0.6=0.74 vs 0.7*0.7+0.3*0.7=0.7
	// actually a still wins; test tie-break separately
	ids, err = Rank("q", []Candidate{{ID: "z", Content: "x"}, {ID: "a", Content: "y"}},
		map[string]map[string]float64{"bge-m3": {"z": 0.5, "a": 0.5}, "qwen3-embedding": {"z": 0.5, "a": 0.5}}, cfg, 2)
	if err != nil || ids[0] != "a" || ids[1] != "z" {
		t.Fatalf("tie order = %v err=%v", ids, err)
	}
}

func TestConfigValidation(t *testing.T) {
	bad := Config{Weights: map[string]float64{"a": 0.5}, Alpha: 0.1}
	if err := bad.Validate(); err == nil {
		t.Fatal("weights must sum to 1")
	}
	bad = Config{Weights: map[string]float64{"a": math.NaN()}, Alpha: 0.1}
	if err := bad.Validate(); err == nil {
		t.Fatal("NaN weight must fail")
	}
	bad = DefaultConfig()
	bad.Alpha = 1
	if err := bad.Validate(); err == nil {
		t.Fatal("alpha > 0.5 must fail")
	}
	if _, err := Rank("q", nil, nil, bad, 10); err == nil {
		t.Fatal("Rank must validate config")
	}
}
