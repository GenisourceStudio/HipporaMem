package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/ux"
)

func testConfig(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "core.db")
	s, err := sqlitecore.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf("core_server:\n  db_path: %q\nstorage:\n  db_path: %q\ngateway:\n  base_url: http://127.0.0.1:3425\n  token: test-token\n  model: test-model\nembedding:\n  provider: lexvec\n", db, filepath.Join(dir, "legacy.db"))
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDiagnosticsCLIIsOfflineAndReportsPrerequisites(t *testing.T) {
	path := testConfig(t)
	var out bytes.Buffer
	report, err := run(context.Background(), []string{"-config", path}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Failures != 0 {
		t.Fatalf("report = %+v", report)
	}
	if !strings.Contains(out.String(), `"status": "skipped"`) {
		t.Fatalf("network probes should be skipped offline: %s", out.String())
	}
	for _, check := range report.Checks {
		if check.Name == "gateway_token" && strings.Contains(check.Detail, "test-token") {
			t.Fatal("diagnostics echoed a credential")
		}
	}
}

func TestDiagnosticsCLIReportsBadConfig(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.yaml")
	report, err := run(context.Background(), []string{"-config", missing}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.Failures == 0 {
		t.Fatalf("missing config should fail: %+v", report)
	}
	if _, err := run(context.Background(), []string{"unexpected"}, &bytes.Buffer{}); !ux.IsUsage(err) {
		t.Fatalf("want usage error, got %v", err)
	}
}
