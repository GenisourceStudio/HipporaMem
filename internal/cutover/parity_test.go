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

func TestRetirementGateHasRecordedHumanDecisions(t *testing.T) {
	g := Current()
	if !g.CapabilityParity {
		t.Fatal("Core capability parity is established")
	}
	if !g.ClientMigration || !g.BreakingChangeApproved {
		t.Fatalf("2026-12-18 user-authorized migration/approval not recorded: %+v", g)
	}
	if len(BreakingChanges) == 0 || BreakingChanges[0].ApprovedBy != "user" {
		t.Fatalf("BreakingChanges = %+v", BreakingChanges)
	}
	// Even when the gate is ready, legacy entry points still exist -> Missing reports them.
	missing := g.Missing()
	if len(missing) != 1 || !strings.Contains(missing[0], "legacy entrypoint") {
		t.Fatalf("missing = %v", missing)
	}
}

func TestRetirementGateReadyOnlyWhenAllGatesSet(t *testing.T) {
	g := RetirementGate{CapabilityParity: true, ClientMigration: true, BreakingChangeApproved: true}
	if !g.Ready() || len(g.Missing()) != 0 {
		t.Fatalf("gate = %+v missing=%v", g, g.Missing())
	}
}

func TestTranslateMemorySearchBody(t *testing.T) {
	out, err := TranslateMemorySearchBody([]byte(`{"query":"x","limit":5}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"top_k":5`) {
		t.Fatalf("out = %s", out)
	}
	if _, err := TranslateMemorySearchBody([]byte(`{"query":"x","bogus":1}`)); err == nil {
		t.Fatal("unknown field must fail")
	}
}

func TestTranslateEventBodyReportsUnmapped(t *testing.T) {
	out, unmapped, err := TranslateEventBody([]byte(`{"event_id":"e1","content":"hello"}`))
	if err != nil || len(unmapped) != 0 || !strings.Contains(string(out), `"content":"hello"`) {
		t.Fatalf("out=%s unmapped=%v err=%v", out, unmapped, err)
	}
	_, unmapped, err = TranslateEventBody([]byte(`{"event_id":"e1","content":"hello","raw_transcript":"..."}`))
	if err == nil || len(unmapped) != 1 || unmapped[0] != "raw_transcript" {
		t.Fatalf("unmapped=%v err=%v", unmapped, err)
	}
}

func TestHTTPMigrationCoversAllRoutes(t *testing.T) {
	if len(HTTPMigration) != len(HTTPRoutes) {
		t.Fatalf("migration map %d != routes %d", len(HTTPMigration), len(HTTPRoutes))
	}
	for i := range HTTPMigration {
		if HTTPMigration[i].ToPath == "" {
			t.Fatalf("missing target at %d", i)
		}
	}
}
