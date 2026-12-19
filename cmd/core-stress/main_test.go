package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/ops"
)

func TestRunCLIProducesAcceptedReport(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-writers", "2", "-readers", "1", "-iterations", "5"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, stderr.String())
	}
	var report ops.StressReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v (stdout: %s)", err, stdout.String())
	}
	if report.WritesOK+report.WriteErrors != 10 {
		t.Errorf("write attempts = %d, want 10", report.WritesOK+report.WriteErrors)
	}
	if !report.IntegrityOK || !ops.StressAcceptable(report) {
		t.Fatalf("report not acceptable: %+v", report)
	}
}

func TestRunCLIWritesJSONFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-writers", "1", "-readers", "1", "-iterations", "2", "-out", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("unexpected stdout: %s", stdout.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report ops.StressReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report file: %v", err)
	}
	if report.MemoryCount != 2 {
		t.Errorf("memory count = %d, want 2", report.MemoryCount)
	}
}

func TestRunCLIDoesNotAcceptDatabasePath(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-db", "/path/to/production.db"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 for unknown -db flag; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "flag provided but not defined") {
		t.Errorf("unexpected stderr: %s", stderr.String())
	}
}

func TestRunCLIRejectsBadDuration(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-duration", "not-a-duration"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit = %d, want 2; stderr: %s", code, stderr.String())
	}
}
