package eval

import (
	"encoding/json"
	"testing"
)

// TestCategoryAccuracyUnknownDistinctFromZero guards the reporting contract:
// a category with no questions must be distinguishable from a category scored
// zero, otherwise a conversation that never covers open_domain looks the same
// as one that fails every open_domain question (docs 18 §10.7).
func TestCategoryAccuracyUnknownDistinctFromZero(t *testing.T) {
	r := newLoCoMoReport()

	// Category 1: zero questions.
	// Category 4: questions, all wrong.
	r.Tally(LoCoMoCatSingleHop).Total = 5 // Correct stays 0
	r.Total = 5
	r.finalize()

	if _, known := r.CategoryAccuracyKnown(LoCoMoCatMultiHop); known {
		t.Error("multi_hop with no questions reported as known")
	}
	acc, known := r.CategoryAccuracyKnown(LoCoMoCatSingleHop)
	if !known {
		t.Fatal("single_hop should be known")
	}
	if acc != 0 {
		t.Errorf("single_hop accuracy = %v, want 0", acc)
	}

	// JSON must carry null for the uncovered category, not 0.
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		ByCategory map[string]struct {
			Total    int      `json:"total"`
			Accuracy *float64 `json:"accuracy"`
		} `json:"by_category"`
	}
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if got := decoded.ByCategory["single_hop"]; got.Accuracy == nil || *got.Accuracy != 0 {
		t.Errorf("single_hop json accuracy = %v, want 0", got.Accuracy)
	}
	// multi_hop has no entry at all because it was never tallied.
	if _, present := decoded.ByCategory["multi_hop"]; present {
		t.Error("multi_hop should be absent (never tallied)")
	}
}

// TestCategoryLowConfidenceFlagsSmallSamples checks the threshold behaviour.
func TestCategoryLowConfidenceFlagsSmallSamples(t *testing.T) {
	r := newLoCoMoReport()
	small := r.Tally(LoCoMoCatOpenDomain)
	small.Total, small.Correct = MinReliableSamples-1, 1
	big := r.Tally(LoCoMoCatSingleHop)
	big.Total, big.Correct = MinReliableSamples, MinReliableSamples
	r.Total = small.Total + big.Total
	r.Correct = small.Correct + big.Correct
	r.finalize()

	if !r.CategoryLowConfidence(LoCoMoCatOpenDomain) {
		t.Errorf("%d questions should be flagged low confidence", MinReliableSamples-1)
	}
	if r.CategoryLowConfidence(LoCoMoCatSingleHop) {
		t.Errorf("%d questions should not be flagged low confidence", MinReliableSamples)
	}

	// The JSON exposes the flag so downstream tools can mark it too.
	b, _ := json.Marshal(r)
	var decoded struct {
		ByCategory map[string]struct {
			LowConfidence bool `json:"low_confidence"`
		} `json:"by_category"`
	}
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.ByCategory["open_domain"].LowConfidence {
		t.Error("open_domain json low_confidence = false, want true")
	}
	if decoded.ByCategory["single_hop"].LowConfidence {
		t.Error("single_hop json low_confidence = true, want false")
	}
}

// TestEmptyCategoryAccuracyIsNil ensures an untouched category serialises null.
func TestEmptyCategoryAccuracyIsNil(t *testing.T) {
	var tally CatTally
	tally.setAccuracy()
	if tally.Accuracy != nil {
		t.Errorf("empty tally accuracy = %v, want nil", *tally.Accuracy)
	}
	if tally.LowConfidence {
		t.Error("empty tally flagged low confidence")
	}
}
