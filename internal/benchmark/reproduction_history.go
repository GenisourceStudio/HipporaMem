package benchmark

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ReproductionHistorySchemaVersion = "reproduction-history-v1"

type ReproductionHistoryRecord struct {
	SchemaVersion string `json:"schema_version"`
	ReproductionID string `json:"reproduction_id"`
	OriginalDecisionID string `json:"original_decision_id"`
	Status ReproductionStatus `json:"status"`
	ReasonCode string `json:"reason_code"`
	ReportPath string `json:"report_path"`
	ReportSHA256 string `json:"report_sha256"`
	RecordedAt time.Time `json:"recorded_at"`
}

type ReproductionHistoryFilter struct {
	DecisionID string
	Status ReproductionStatus
}

func NewReproductionHistoryRecord(reportPath string, report ReproductionReport, recordedAt time.Time) (ReproductionHistoryRecord, error) {
	if report.SchemaVersion != ReproductionReportSchemaVersion || strings.TrimSpace(report.OriginalDecisionID) == "" {
		return ReproductionHistoryRecord{}, fmt.Errorf("invalid reproduction report")
	}
	if recordedAt.IsZero() { recordedAt = time.Now().UTC() }
	data, err := os.ReadFile(reportPath)
	if err != nil { return ReproductionHistoryRecord{}, fmt.Errorf("read reproduction report: %w", err) }
	var persisted ReproductionReport
	if err := json.Unmarshal(data, &persisted); err != nil { return ReproductionHistoryRecord{}, fmt.Errorf("decode reproduction report: %w", err) }
	if persisted.SchemaVersion != report.SchemaVersion || persisted.OriginalDecisionID != report.OriginalDecisionID || persisted.Status != report.Status || persisted.ReasonCode != report.ReasonCode {
		return ReproductionHistoryRecord{}, fmt.Errorf("persisted reproduction report does not match supplied report")
	}
	digest := SHA256(data)
	return ReproductionHistoryRecord{
		SchemaVersion: ReproductionHistorySchemaVersion,
		ReproductionID: SHA256([]byte(digest + "\n" + recordedAt.UTC().Format(time.RFC3339Nano))),
		OriginalDecisionID: report.OriginalDecisionID,
		Status: report.Status,
		ReasonCode: report.ReasonCode,
		ReportPath: reportPath,
		ReportSHA256: digest,
		RecordedAt: recordedAt.UTC(),
	}, nil
}

// AppendReproductionHistory appends one immutable JSONL record. Duplicate IDs
// are rejected. Like the other local JSONL ledgers, this load-then-append
// operation assumes a single writer; it is not a cross-process transaction.
func AppendReproductionHistory(path string, record ReproductionHistoryRecord) error {
	if record.SchemaVersion != ReproductionHistorySchemaVersion || record.ReproductionID == "" || record.OriginalDecisionID == "" || record.ReportPath == "" || len(record.ReportSHA256) != 64 || record.RecordedAt.IsZero() {
		return fmt.Errorf("invalid reproduction history record")
	}
	switch record.Status {
	case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible:
	default: return fmt.Errorf("invalid reproduction status %q", record.Status)
	}
	if _, err := os.Stat(record.ReportPath); err != nil { return fmt.Errorf("reproduction report unavailable: %w", err) }
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { return err }
	if _, err := os.Stat(path); err == nil {
		records, err := LoadReproductionHistory(path)
		if err != nil { return err }
		for _, old := range records {
			if old.ReproductionID == record.ReproductionID { return fmt.Errorf("reproduction %q already exists", record.ReproductionID) }
		}
	} else if !os.IsNotExist(err) { return err }
	data, err := json.Marshal(record)
	if err != nil { return err }
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil { return err }
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil { return err }
	return f.Sync()
}

func LoadReproductionHistory(path string) ([]ReproductionHistoryRecord, error) {
	f, err := os.Open(path)
	if err != nil { return nil, err }
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var records []ReproductionHistoryRecord
	seen := map[string]bool{}
	for line := 1; scanner.Scan(); line++ {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" { continue }
		var record ReproductionHistoryRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil { return nil, fmt.Errorf("decode reproduction history line %d: %w", line, err) }
		if record.SchemaVersion != ReproductionHistorySchemaVersion || record.ReproductionID == "" || record.OriginalDecisionID == "" || record.ReportPath == "" || len(record.ReportSHA256) != 64 || record.RecordedAt.IsZero() {
			return nil, fmt.Errorf("invalid reproduction history line %d", line)
		}
		switch record.Status { case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible: default: return nil, fmt.Errorf("invalid reproduction history status on line %d", line) }
		if seen[record.ReproductionID] { return nil, fmt.Errorf("duplicate reproduction ID %q", record.ReproductionID) }
		seen[record.ReproductionID] = true
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil { return nil, err }
	return records, nil
}

func QueryReproductionHistory(path string, filter ReproductionHistoryFilter) ([]ReproductionHistoryRecord, error) {
	if filter.Status != "" {
		switch filter.Status {
		case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible:
		default:
			return nil, fmt.Errorf("invalid reproduction status filter %q", filter.Status)
		}
	}
	records, err := LoadReproductionHistory(path)
	if os.IsNotExist(err) { return []ReproductionHistoryRecord{}, nil }
	if err != nil { return nil, err }
	result := make([]ReproductionHistoryRecord, 0)
	for _, record := range records {
		if filter.DecisionID != "" && record.OriginalDecisionID != filter.DecisionID { continue }
		if filter.Status != "" && record.Status != filter.Status { continue }
		result = append(result, record)
	}
	return result, nil
}

func FindReproductionHistory(path, reproductionID string) (ReproductionHistoryRecord, error) {
	if reproductionID == "" { return ReproductionHistoryRecord{}, fmt.Errorf("reproduction ID is required") }
	records, err := LoadReproductionHistory(path)
	if err != nil { return ReproductionHistoryRecord{}, err }
	for _, record := range records { if record.ReproductionID == reproductionID { return record, nil } }
	return ReproductionHistoryRecord{}, fmt.Errorf("reproduction %q not found", reproductionID)
}

func VerifyReproductionHistory(path, reproductionID string) (ReproductionReport, ReproductionHistoryRecord, error) {
	record, err := FindReproductionHistory(path, reproductionID)
	if err != nil { return ReproductionReport{}, ReproductionHistoryRecord{}, err }
	data, err := os.ReadFile(record.ReportPath)
	if err != nil { return ReproductionReport{}, record, fmt.Errorf("read reproduction report: %w", err) }
	if SHA256(data) != record.ReportSHA256 { return ReproductionReport{}, record, fmt.Errorf("reproduction report SHA-256 mismatch") }
	var report ReproductionReport
	if err := json.Unmarshal(data, &report); err != nil { return ReproductionReport{}, record, fmt.Errorf("decode reproduction report: %w", err) }
	if report.SchemaVersion != ReproductionReportSchemaVersion { return ReproductionReport{}, record, fmt.Errorf("unsupported reproduction report schema %q", report.SchemaVersion) }
	if report.OriginalDecisionID != record.OriginalDecisionID || report.Status != record.Status || report.ReasonCode != record.ReasonCode {
		return ReproductionReport{}, record, fmt.Errorf("reproduction report identity or status mismatch")
	}
	return report, record, nil
}
