package benchmark

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewReproductionReport(t *testing.T) {
	original := &ReleaseArtifact{Decision:ReleaseDecision{Status:ReleaseApproved}}
	originalID, err := releaseDecisionID(*original)
	if err != nil { t.Fatal(err) }
	original.DecisionID = originalID
	reproduced := &ReleaseArtifact{DecisionID:originalID, Decision:ReleaseDecision{Status:ReleaseApproved}}
	got := NewReproductionReport(originalID, original, reproduced, nil)
	if got.Status != ReproductionIdentical || got.ReasonCode != "REPLAY_EVIDENCE_IDENTICAL" {
		t.Fatalf("unexpected identical report: %+v", got)
	}
	reproduced.Decision.Status = ReleaseRejected
	got = NewReproductionReport(originalID, original, reproduced, nil)
	if got.Status != ReproductionDifferent || got.ReasonCode != "REPLAY_EVIDENCE_DIFFERS" {
		t.Fatalf("unexpected different report: %+v", got)
	}
	got = NewReproductionReport(originalID, original, nil, os.ErrNotExist)
	if got.Status != ReproductionNotReproducible || got.ReasonCode != "SOURCE_EVIDENCE_UNAVAILABLE_OR_INVALID" {
		t.Fatalf("unexpected not reproducible report: %+v", got)
	}
}

func TestWriteReproductionReportIsImmutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reproduction.json")
	report := NewReproductionReport("decision-a", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(path, report); err != nil { t.Fatal(err) }
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := WriteReproductionReport(path, report); err == nil { t.Fatal("expected overwrite to fail") }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(before) != string(after) { t.Fatal("existing reproduction report was modified") }
}
