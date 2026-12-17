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

func TestAllLegacyCapabilitiesHaveCoreCounterparts(t *testing.T) {
	if gaps := Gaps(); len(gaps) != 0 {
		t.Fatalf("cutover gaps remain: %v", gaps)
	}
}

func TestIngestSeamIsDeclaredCovered(t *testing.T) {
	for _, r := range HTTPRoutes {
		if strings.Contains(r.Legacy, "/api/v1/events") && r.Status != "covered" {
			t.Fatal("Core IngestEvent seam exists; inventory must reflect coverage")
		}
	}
}

func TestRetirementGateRequiresExternalDecisions(t *testing.T) {
	g := Current()
	if !g.CapabilityParity {
		t.Fatal("Core capability parity is established")
	}
	if g.Ready() {
		t.Fatal("retirement must not be ready without client migration and Breaking Change approval")
	}
	missing := g.Missing()
	if len(missing) < 2 {
		t.Fatalf("missing gates = %v", missing)
	}
	joined := strings.Join(missing, "|")
	if !strings.Contains(joined, "client migration") || !strings.Contains(joined, "Breaking Change") {
		t.Fatalf("external decision gates not reported: %v", missing)
	}
}

func TestRetirementGateReadyOnlyWhenAllGatesSet(t *testing.T) {
	g := RetirementGate{CapabilityParity: true, ClientMigration: true, BreakingChangeApproved: true}
	if !g.Ready() || len(g.Missing()) != 0 {
		t.Fatalf("gate = %+v missing=%v", g, g.Missing())
	}
}
