package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const ReproductionReportSchemaVersion = "release-reproduction-report-v2"

type ReproductionStatus string

const (
	ReproductionIdentical ReproductionStatus = "IDENTICAL"
	ReproductionDifferent ReproductionStatus = "DIFFERENT"
	ReproductionNotReproducible ReproductionStatus = "NOT_REPRODUCIBLE"
)

const (
	ReproductionReasonIdentical = "REPLAY_EVIDENCE_IDENTICAL"
	ReproductionReasonDifferent = "REPLAY_EVIDENCE_DIFFERS"
	ReproductionReasonArtifactNotFound = "DECISION_NOT_FOUND"
	ReproductionReasonArtifactHashMismatch = "ARTIFACT_HASH_MISMATCH"
	ReproductionReasonArtifactUnavailable = "ARTIFACT_UNAVAILABLE"
	ReproductionReasonArtifactInvalid = "ARTIFACT_INVALID"
	ReproductionReasonArtifactSchemaUnsupported = "ARTIFACT_SCHEMA_UNSUPPORTED"
	ReproductionReasonBaselineUnavailable = "BASELINE_EVIDENCE_UNAVAILABLE"
	ReproductionReasonBaselineHashMismatch = "BASELINE_HASH_MISMATCH"
	ReproductionReasonProfileUnavailable = "PROFILE_EVIDENCE_UNAVAILABLE"
	ReproductionReasonProfileHashMismatch = "PROFILE_HASH_MISMATCH"
	ReproductionReasonProfileSchemaUnsupported = "PROFILE_SCHEMA_UNSUPPORTED"
	ReproductionReasonRunUnavailable = "RUN_EVIDENCE_UNAVAILABLE"
	ReproductionReasonRunHashMismatch = "RUN_HASH_MISMATCH"
	ReproductionReasonRegistryUnavailable = "REGISTRY_EVIDENCE_UNAVAILABLE"
	ReproductionReasonReplayFailed = "REPLAY_EXECUTION_FAILED"
	ReproductionReasonArtifactMissing = "REPLAY_ARTIFACT_MISSING"
)

type EvidenceDifference struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Original any `json:"original,omitempty"`
	Reproduced any `json:"reproduced,omitempty"`
}

type ReproductionReport struct {
	SchemaVersion string `json:"schema_version"`
	OriginalDecisionID string `json:"original_decision_id"`
	Status ReproductionStatus `json:"status"`
	ReasonCode string `json:"reason_code"`
	Reason string `json:"reason,omitempty"`
	OriginalStatus ReleaseStatus `json:"original_status,omitempty"`
	ReproducedStatus ReleaseStatus `json:"reproduced_status,omitempty"`
	ReproducedDecisionID string `json:"reproduced_decision_id,omitempty"`
	Differences []EvidenceDifference `json:"differences,omitempty"`
	DifferencesTruncated bool `json:"differences_truncated,omitempty"`
}

const maxReproductionDifferences = 100

func NewReproductionFailureReport(originalID string, original *ReleaseArtifact, reasonCode string, replayErr error) ReproductionReport {
	report := ReproductionReport{SchemaVersion: ReproductionReportSchemaVersion, OriginalDecisionID: originalID, Status: ReproductionNotReproducible, ReasonCode: reasonCode}
	if report.ReasonCode == "" { report.ReasonCode = ReproductionReasonReplayFailed }
	if replayErr != nil { report.Reason = replayErr.Error() }
	if original != nil { report.OriginalStatus = original.Decision.Status }
	return report
}

func NewReproductionReport(originalID string, original, reproduced *ReleaseArtifact, replayErr error) ReproductionReport {
	if replayErr != nil {
		return NewReproductionFailureReport(originalID, original, ClassifyReproductionError(replayErr), replayErr)
	}
	if original == nil || reproduced == nil {
		return NewReproductionFailureReport(originalID, original, ReproductionReasonArtifactMissing, fmt.Errorf("original and reproduced release artifacts are required"))
	}
	report := ReproductionReport{SchemaVersion: ReproductionReportSchemaVersion, OriginalDecisionID: originalID, OriginalStatus: original.Decision.Status, ReproducedStatus: reproduced.Decision.Status, ReproducedDecisionID: reproduced.DecisionID}
	originalDigest, originalErr := releaseDecisionID(*original)
	reproducedDigest, reproducedErr := releaseDecisionID(*reproduced)
	if originalErr == nil && reproducedErr == nil && originalDigest == reproducedDigest && originalDigest == reproduced.DecisionID {
		report.Status = ReproductionIdentical
		report.ReasonCode = ReproductionReasonIdentical
		report.Reason = "replayed decision and all captured evidence match the original artifact"
		return report
	}
	report.Status = ReproductionDifferent
	report.ReasonCode = ReproductionReasonDifferent
	report.Reason = "replayed decision or captured evidence differs from the original artifact"
	report.Differences, report.DifferencesTruncated = DiffReleaseArtifacts(*original, *reproduced, maxReproductionDifferences)
	return report
}

// ClassifyReproductionError maps verification and replay failures to stable,
// machine-readable reason codes. Error text remains available in the report.
func ClassifyReproductionError(err error) string {
	if err == nil { return ReproductionReasonReplayFailed }
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "release decision") && strings.Contains(message, "not found"):
		return ReproductionReasonArtifactNotFound
	case strings.Contains(message, "baseline") && strings.Contains(message, "not found"):
		return ReproductionReasonRegistryUnavailable
	case strings.Contains(message, "run ") && strings.Contains(message, "not found"):
		return ReproductionReasonRegistryUnavailable
	case strings.Contains(message, "release artifact sha-256 mismatch"):
		return ReproductionReasonArtifactHashMismatch
	case strings.Contains(message, "read release artifact"):
		return ReproductionReasonArtifactUnavailable
	case strings.Contains(message, "decode release artifact"):
		return ReproductionReasonArtifactInvalid
	case strings.Contains(message, "unsupported release artifact schema"):
		return ReproductionReasonArtifactSchemaUnsupported
	case strings.Contains(message, "baseline report sha-256 mismatch"):
		return ReproductionReasonBaselineHashMismatch
	case strings.Contains(message, "read baseline report"):
		return ReproductionReasonBaselineUnavailable
	case strings.Contains(message, "release profile sha-256 mismatch"):
		return ReproductionReasonProfileHashMismatch
	case strings.Contains(message, "unsupported evaluation profile schema"):
		return ReproductionReasonProfileSchemaUnsupported
	case strings.Contains(message, "read release profile"):
		return ReproductionReasonProfileUnavailable
	case strings.Contains(message, "run ") && strings.Contains(message, "report sha-256 mismatch"):
		return ReproductionReasonRunHashMismatch
	case strings.Contains(message, "read run "):
		return ReproductionReasonRunUnavailable
	case strings.Contains(message, "registry") || strings.Contains(message, "baseline"):
		return ReproductionReasonRegistryUnavailable
	default:
		return ReproductionReasonReplayFailed
	}
}

// DiffReleaseArtifacts compares the serialized decision evidence, ignoring the
// content-addressed DecisionID itself because it is derived from that evidence.
func DiffReleaseArtifacts(original, reproduced ReleaseArtifact, limit int) ([]EvidenceDifference, bool) {
	left := releaseArtifactComparable(original)
	right := releaseArtifactComparable(reproduced)
	differences := make([]EvidenceDifference, 0)
	truncated := false
	appendDifference := func(diff EvidenceDifference) {
		if len(differences) >= limit { truncated = true; return }
		differences = append(differences, diff)
	}
	var walk func(path string, a, b any)
	walk = func(path string, a, b any) {
		if truncated { return }
		if len(differences) >= limit { truncated = true; return }
		am, aok := a.(map[string]any)
		bm, bok := b.(map[string]any)
		if aok && bok {
			keys := make(map[string]bool, len(am)+len(bm))
			for key := range am { keys[key] = true }
			for key := range bm { keys[key] = true }
			ordered := make([]string, 0, len(keys))
			for key := range keys { ordered = append(ordered, key) }
			sort.Strings(ordered)
			for _, key := range ordered {
				av, aexists := am[key]; bv, bexists := bm[key]
				child := path + "." + key
				if !aexists { appendDifference(EvidenceDifference{Path:child, Kind:"ADDED", Reproduced:bv}); if truncated { return }; continue }
				if !bexists { appendDifference(EvidenceDifference{Path:child, Kind:"REMOVED", Original:av}); if truncated { return }; continue }
				walk(child, av, bv)
				if truncated { return }
			}
			return
		}
		aa, aArray := a.([]any); ba, bArray := b.([]any)
		if aArray && bArray {
			max := len(aa); if len(ba) > max { max = len(ba) }
			for i := 0; i < max; i++ {
				child := fmt.Sprintf("%s[%d]", path, i)
				if i >= len(aa) { appendDifference(EvidenceDifference{Path:child, Kind:"ADDED", Reproduced:ba[i]}); if truncated { return }; continue }
				if i >= len(ba) { appendDifference(EvidenceDifference{Path:child, Kind:"REMOVED", Original:aa[i]}); if truncated { return }; continue }
				walk(child, aa[i], ba[i])
				if truncated { return }
			}
			return
		}
		if !jsonValuesEqual(a, b) {
			appendDifference(EvidenceDifference{Path:path, Kind:"CHANGED", Original:a, Reproduced:b})
		}
	}
	walk("artifact", left, right)
	return differences, truncated
}

func releaseArtifactComparable(artifact ReleaseArtifact) map[string]any {
	data, _ := json.Marshal(artifact)
	var value map[string]any
	_ = json.Unmarshal(data, &value)
	delete(value, "decision_id")
	return value
}

func jsonValuesEqual(a, b any) bool {
	aa, _ := json.Marshal(a); bb, _ := json.Marshal(b)
	return string(aa) == string(bb)
}

// WriteReproductionReport publishes a reproduction report without overwriting
// an existing result.
func WriteReproductionReport(path string, report ReproductionReport) error {
	if report.SchemaVersion != ReproductionReportSchemaVersion || report.OriginalDecisionID == "" { return fmt.Errorf("invalid reproduction report") }
	switch report.Status {
	case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible:
	default: return fmt.Errorf("invalid reproduction status %q", report.Status)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { return err }
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil { return err }
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil { return fmt.Errorf("create immutable reproduction report: %w", err) }
	if _, err := file.Write(data); err != nil { file.Close(); return err }
	if err := file.Sync(); err != nil { file.Close(); return err }
	return file.Close()
}
