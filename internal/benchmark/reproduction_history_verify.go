package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
)

// ReproductionHistoryVerification summarizes a read-only audit of every report
// referenced by a reproduction history registry.
type ReproductionHistoryVerification struct {
	Total    int                                  `json:"total"`
	Verified int                                  `json:"verified"`
	Failed   int                                  `json:"failed"`
	Failures []ReproductionHistoryVerificationFailure `json:"failures,omitempty"`
}

type ReproductionHistoryVerificationFailure struct {
	ReproductionID string `json:"reproduction_id"`
	Error          string `json:"error"`
}

// VerifyReproductionHistoryRegistry validates the registry structure and every
// referenced report. It does not modify either the registry or report files.
// A readable registry with invalid report evidence returns a summary and nil
// error; callers can use Failed to decide whether the audit passed.
func VerifyReproductionHistoryRegistry(path string) (ReproductionHistoryVerification, error) {
	records, err := LoadReproductionHistory(path)
	if err != nil {
		return ReproductionHistoryVerification{}, fmt.Errorf("load reproduction history: %w", err)
	}
	result := ReproductionHistoryVerification{
		Total: len(records),
		Failures: make([]ReproductionHistoryVerificationFailure, 0),
	}
	for _, record := range records {
		if _, err := verifyReproductionHistoryRecord(record); err != nil {
			result.Failed++
			result.Failures = append(result.Failures, ReproductionHistoryVerificationFailure{
				ReproductionID: record.ReproductionID,
				Error: err.Error(),
			})
			continue
		}
		result.Verified++
	}
	return result, nil
}

func verifyReproductionHistoryRecord(record ReproductionHistoryRecord) (ReproductionReport, error) {
	data, err := os.ReadFile(record.ReportPath)
	if err != nil {
		return ReproductionReport{}, fmt.Errorf("read reproduction report: %w", err)
	}
	if SHA256(data) != record.ReportSHA256 {
		return ReproductionReport{}, fmt.Errorf("reproduction report SHA-256 mismatch")
	}
	var report ReproductionReport
	if err := json.Unmarshal(data, &report); err != nil {
		return ReproductionReport{}, fmt.Errorf("decode reproduction report: %w", err)
	}
	if report.SchemaVersion != ReproductionReportSchemaVersion {
		return ReproductionReport{}, fmt.Errorf("unsupported reproduction report schema %q", report.SchemaVersion)
	}
	if report.OriginalDecisionID != record.OriginalDecisionID || report.Status != record.Status || report.ReasonCode != record.ReasonCode {
		return ReproductionReport{}, fmt.Errorf("reproduction report identity or status mismatch")
	}
	return report, nil
}
