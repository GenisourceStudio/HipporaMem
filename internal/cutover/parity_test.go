package cutover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
			return ""
		}
		dir = parent
	}
}

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHTTPInventoryMatchesRegisteredRoutes(t *testing.T) {
	legacy := read(t, "internal/httpapi/server.go")
	core := read(t, "internal/httpapi/core_server.go")
	for _, r := range HTTPRoutes {
		path := strings.Fields(r.Legacy)[1]
		path = strings.TrimSuffix(path, "{id}")
		if !strings.Contains(legacy, `"`+path+`"`) && !strings.Contains(legacy, `"`+path) {
			t.Errorf("legacy route %q missing from server.go", path)
		}
		if r.Core != "-" {
			cp := strings.Fields(r.Core)[1]
			cp = strings.TrimSuffix(cp, "{id}")
			cp = strings.TrimSuffix(cp, "(Context)")
			if cp == "/api/v2/recall" || cp == "/health" || cp == "/api/v2/memories" {
				if !strings.Contains(core, `"`+cp+`"`) {
					t.Errorf("core route %q missing from core_server.go", cp)
				}
			}
		}
	}
}

func TestGapsIdentifiesEventIngestionBlocker(t *testing.T) {
	gaps := Gaps()
	if len(gaps) == 0 {
		t.Fatal("expected cutover gaps")
	}
	found := false
	for _, g := range gaps {
		if strings.Contains(g, "POST /api/v1/events") || strings.Contains(g, "hippora_ingest_event") {
			found = true
		}
	}
	if !found {
		t.Fatalf("event-ingestion blocker not recorded: %v", gaps)
	}
}

func TestNoSilentCoverageClaimForIngest(t *testing.T) {
	for _, r := range HTTPRoutes {
		if strings.Contains(r.Legacy, "/api/v1/events") && r.Status == "covered" {
			t.Fatal("event ingestion must not be claimed covered without a Core equivalent")
		}
	}
}
