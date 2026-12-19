package memoryconfidence

import (
	"math"
	"testing"
)

func TestUpdateIgnoresDuplicateEvidenceIDs(t *testing.T) {
	one := []Evidence{{ID: "e1", Supports: true, Strength: 1}}
	a, _ := Update(0.5, one)
	b, _ := Update(0.5, append(append([]Evidence{}, one...), one...))
	if math.Abs(a.Confidence-b.Confidence) > 1e-9 || b.IgnoredDuplicates != 1 {
		t.Fatalf("duplicates changed confidence: %+v vs %+v", a, b)
	}
}

func TestUpdateDistinctEvidenceMovesWithoutLinearCounting(t *testing.T) {
	current := 0.5
	var last float64 = current
	for i := 0; i < 5; i++ {
		r, err := Update(current, []Evidence{{ID: "support-" + string(rune('a'+i)), Supports: true, Strength: 1}})
		if err != nil {
			t.Fatal(err)
		}
		if r.Confidence <= last {
			t.Fatalf("supporting evidence did not increase: %.4f <= %.4f", r.Confidence, last)
		}
		last = r.Confidence
		current = r.Confidence
	}
	// saturation: five distinct supports never reach 1.0
	r, _ := Update(0.5, []Evidence{
		{ID: "s1", Supports: true, Strength: 1}, {ID: "s2", Supports: true, Strength: 1},
		{ID: "s3", Supports: true, Strength: 1}, {ID: "s4", Supports: true, Strength: 1},
		{ID: "s5", Supports: true, Strength: 1},
	})
	if r.Confidence >= 0.95 {
		t.Fatalf("confidence saturated too fast: %v", r.Confidence)
	}
}

func TestUpdateContradictionReducesAndBounds(t *testing.T) {
	r, err := Update(0.8, []Evidence{{ID: "c1", Supports: false, Strength: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Confidence >= 0.8 || r.Confidence < 0 {
		t.Fatalf("contradiction result = %+v", r)
	}
	r2, err := Update(0.1, []Evidence{{ID: "c2", Supports: false, Strength: 1}, {ID: "c3", Supports: false, Strength: 1}})
	if err != nil || r2.Confidence < 0 {
		t.Fatalf("bounds violated: %+v err=%v", r2, err)
	}
}

func TestUpdateValidation(t *testing.T) {
	if _, err := Update(1.2, nil); err == nil {
		t.Fatal("invalid current confidence must fail")
	}
	if _, err := Update(0.5, []Evidence{{ID: "", Supports: true}}); err == nil {
		t.Fatal("empty evidence ID must fail")
	}
	if _, err := Update(0.5, []Evidence{{ID: "e", Supports: true, Strength: 2}}); err == nil {
		t.Fatal("invalid strength must fail")
	}
}
