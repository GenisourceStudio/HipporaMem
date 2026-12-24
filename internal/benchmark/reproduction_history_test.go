package benchmark

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReproductionHistoryAppendQueryAndVerify(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-a", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	if record.ReproductionID == record.ReportSHA256 { t.Fatal("attempt ID must be distinct from report digest") }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err == nil { t.Fatal("expected duplicate ID rejection") }

	got, err := QueryReproductionHistory(historyPath, ReproductionHistoryFilter{DecisionID:"decision-a", Status:ReproductionNotReproducible})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].ReproductionID != record.ReproductionID { t.Fatalf("unexpected filtered history: %+v", got) }
	verified, found, err := VerifyReproductionHistory(historyPath, record.ReproductionID)
	if err != nil { t.Fatal(err) }
	if found.ReportSHA256 != record.ReportSHA256 || verified.OriginalDecisionID != "decision-a" { t.Fatalf("unexpected verification result: %+v %+v", verified, found) }
}

func TestVerifyReproductionHistoryDetectsTampering(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-b", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Now().UTC())
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	if err := os.WriteFile(reportPath, []byte("{}"), 0600); err != nil { t.Fatal(err) }
	if _, _, err := VerifyReproductionHistory(historyPath, record.ReproductionID); err == nil { t.Fatal("expected report hash mismatch") }
}


func TestQueryReproductionHistoryRejectsInvalidStatus(t *testing.T) {
	_, err := QueryReproductionHistory(filepath.Join(t.TempDir(), "missing.jsonl"), ReproductionHistoryFilter{Status: ReproductionStatus("UNKNOWN")})
	if err == nil {
		t.Fatal("expected invalid reproduction status filter to fail")
	}
}


func TestVerifyReproductionHistoryRegistryAuditsAllReports(t *testing.T) {
	dir := t.TempDir()
	historyPath := filepath.Join(dir, "history.jsonl")
	var records []ReproductionHistoryRecord
	for _, decisionID := range []string{"decision-a", "decision-b"} {
		reportPath := filepath.Join(dir, decisionID+".json")
		report := NewReproductionReport(decisionID, nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
		record, err := NewReproductionHistoryRecord(reportPath, report, time.Now().UTC())
		if err != nil { t.Fatal(err) }
		if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
		records = append(records, record)
	}
	if err := os.WriteFile(records[1].ReportPath, []byte("{}"), 0600); err != nil { t.Fatal(err) }

	result, err := VerifyReproductionHistoryRegistry(historyPath)
	if err != nil { t.Fatal(err) }
	if result.Total != 2 || result.Verified != 1 || result.Failed != 1 || len(result.Failures) != 1 {
		t.Fatalf("unexpected audit summary: %+v", result)
	}
	if result.Failures[0].ReproductionID != records[1].ReproductionID {
		t.Fatalf("failure not attributed to tampered reproduction: %+v", result.Failures[0])
	}
}

func TestVerifyReproductionHistoryRegistryRejectsInvalidRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(path, []byte("{invalid json}\n"), 0600); err != nil { t.Fatal(err) }
	if _, err := VerifyReproductionHistoryRegistry(path); err == nil {
		t.Fatal("expected malformed registry to fail")
	}
}
