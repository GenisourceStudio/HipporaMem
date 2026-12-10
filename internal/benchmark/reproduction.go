package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const ReproductionReportSchemaVersion = "release-reproduction-report-v1"

type ReproductionStatus string

const (
	ReproductionIdentical ReproductionStatus = "IDENTICAL"
	ReproductionDifferent ReproductionStatus = "DIFFERENT"
	ReproductionNotReproducible ReproductionStatus = "NOT_REPRODUCIBLE"
)

type ReproductionReport struct {
	SchemaVersion string `json:"schema_version"`
	OriginalDecisionID string `json:"original_decision_id"`
	Status ReproductionStatus `json:"status"`
	ReasonCode string `json:"reason_code"`
	Reason string `json:"reason,omitempty"`
	OriginalStatus ReleaseStatus `json:"original_status,omitempty"`
	ReproducedStatus ReleaseStatus `json:"reproduced_status,omitempty"`
	ReproducedDecisionID string `json:"reproduced_decision_id,omitempty"`
}

func NewReproductionReport(originalID string, original, reproduced *ReleaseArtifact, replayErr error) ReproductionReport {
	report := ReproductionReport{SchemaVersion: ReproductionReportSchemaVersion, OriginalDecisionID: originalID}
	if replayErr != nil {
		report.Status = ReproductionNotReproducible
		report.ReasonCode = "SOURCE_EVIDENCE_UNAVAILABLE_OR_INVALID"
		report.Reason = replayErr.Error()
		if original != nil { report.OriginalStatus = original.Decision.Status }
		return report
	}
	if original == nil || reproduced == nil {
		report.Status = ReproductionNotReproducible
		report.ReasonCode = "REPLAY_ARTIFACT_MISSING"
		report.Reason = "original and reproduced release artifacts are required"
		return report
	}
	report.OriginalStatus = original.Decision.Status
	report.ReproducedStatus = reproduced.Decision.Status
	report.ReproducedDecisionID = reproduced.DecisionID
	originalID, originalErr := releaseDecisionID(*original)
	reproducedID, reproducedErr := releaseDecisionID(*reproduced)
	if originalErr == nil && reproducedErr == nil && originalID == reproducedID && originalID == reproduced.DecisionID {
		report.Status = ReproductionIdentical
		report.ReasonCode = "REPLAY_EVIDENCE_IDENTICAL"
		report.Reason = "replayed decision and all captured evidence match the original artifact"
	} else {
		report.Status = ReproductionDifferent
		report.ReasonCode = "REPLAY_EVIDENCE_DIFFERS"
		report.Reason = "replayed decision or captured evidence differs from the original artifact"
	}
	return report
}

// WriteReproductionReport publishes a reproduction report without overwriting
// an existing result.
func WriteReproductionReport(path string, report ReproductionReport) error {
	if report.SchemaVersion != ReproductionReportSchemaVersion || report.OriginalDecisionID == "" {
		return fmt.Errorf("invalid reproduction report")
	}
	switch report.Status {
	case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible:
	default:
		return fmt.Errorf("invalid reproduction status %q", report.Status)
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
