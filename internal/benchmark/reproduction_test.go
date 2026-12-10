package benchmark

import (
	"os"
	"fmt"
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


func TestReproductionReportIncludesFieldLevelDifferences(t *testing.T) {
	original := &ReleaseArtifact{
		Decision: ReleaseDecision{Status:ReleaseApproved, Reasons:[]string{"all gates passed"}},
		ProfilePath:"profile.json",
		ProfileSHA256:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	originalID,err:=releaseDecisionID(*original);if err!=nil{t.Fatal(err)}
	original.DecisionID=originalID
	reproduced:=*original
	reproduced.Decision=ReleaseDecision{Status:ReleaseRejected,Reasons:[]string{"regression detected"}}
	reproduced.ProfileSHA256="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	reproducedID,err:=releaseDecisionID(reproduced);if err!=nil{t.Fatal(err)}
	reproduced.DecisionID=reproducedID

	report:=NewReproductionReport(originalID,original,&reproduced,nil)
	if report.Status!=ReproductionDifferent { t.Fatalf("expected DIFFERENT, got %+v",report) }
	paths:=map[string]bool{}
	for _,diff:=range report.Differences { paths[diff.Path]=true }
	for _,path:=range []string{"artifact.decision.status","artifact.decision.reasons[0]","artifact.profile_sha256"} {
		if !paths[path] { t.Errorf("missing difference path %q in %+v",path,report.Differences) }
	}
}

func TestReproductionDifferenceLimit(t *testing.T) {
	original:=ReleaseArtifact{Decision:ReleaseDecision{Status:ReleaseApproved}}
	reproduced:=ReleaseArtifact{Decision:ReleaseDecision{Status:ReleaseRejected,Reasons:[]string{"one","two","three"}}}
	diffs,truncated:=DiffReleaseArtifacts(original,reproduced,1)
	if len(diffs)!=1 || !truncated { t.Fatalf("expected one diff and truncation, got %d %v",len(diffs),truncated) }
}

func TestClassifyReproductionError(t *testing.T) {
	cases:=[]struct{message,want string}{
		{"release decision \"x\" not found",ReproductionReasonArtifactNotFound},
		{"read release artifact: missing file",ReproductionReasonArtifactUnavailable},
		{"unsupported release artifact schema \"old\"",ReproductionReasonArtifactSchemaUnsupported},
		{"unsupported evaluation profile schema \"old\"",ReproductionReasonProfileSchemaUnsupported},
		{"baseline ID \"base\" not found",ReproductionReasonRegistryUnavailable},
		{"release artifact SHA-256 mismatch",ReproductionReasonArtifactHashMismatch},
		{"baseline report SHA-256 mismatch",ReproductionReasonBaselineHashMismatch},
		{"read release profile: file does not exist",ReproductionReasonProfileUnavailable},
		{"run \"candidate-a\" report SHA-256 mismatch",ReproductionReasonRunHashMismatch},
		{"compare candidate \"candidate-a\": unsupported metric",ReproductionReasonReplayFailed},
	}
	for _,tc:=range cases { if got:=ClassifyReproductionError(fmt.Errorf("%s",tc.message));got!=tc.want { t.Errorf("%q: got %s want %s",tc.message,got,tc.want) } }
}
