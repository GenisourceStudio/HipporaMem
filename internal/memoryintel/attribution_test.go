package memoryintel

import (
	"reflect"
	"strings"
	"testing"

	"hippora/internal/core/domain"
)

func attrMem(id string, refs ...string) domain.Memory {
	m := domain.Memory{ID: domain.MemoryID(id), Type: TypeProjectFact, Content: "fact", Status: domain.MemoryActive}
	if len(refs) > 0 {
		m.SourceRef = refs[0]
		m.SourceRefs = refs[1:]
	}
	return m
}

func TestValidateSourceRefAcceptsOpaqueNamespacesAndRejectsLeaks(t *testing.T) {
	cases := []struct {
		ref   string
		valid bool
	}{
		{ref: "agent://pi/session/abc123", valid: true},
		{ref: "source://survivor", valid: true},
		{ref: "session/123", valid: true},
		{ref: "agent/session/1#event-1", valid: true},
		{ref: "s/1", valid: true},
		{ref: ""},
		{ref: "   "},
		{ref: "notascheme"},
		{ref: "/Users/private/project/session.jsonl#1"},
		{ref: "C:\\Users\\private\\session.jsonl#1"},
		{ref: "\\\\server\\share\\session.jsonl"},
		{ref: "/tmp/pi/sessions/session.jsonl#entry-1"},
		{ref: "workspace/project/session/1"},
		{ref: "session/1?token=abcdef"},
		{ref: "session/1?api_key=abc"},
		{ref: "session/1?password=hunter2"},
		{ref: "session/eyJhbGciOiJIUzI1NiJ9.abc.def"},
		{ref: "session/a b/c"},
		{ref: "123/456"},
	}
	for _, tc := range cases {
		err := ValidateSourceRef(tc.ref)
		if tc.valid {
			if err != nil {
				t.Errorf("ValidateSourceRef(%q) rejected: %v", tc.ref, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("ValidateSourceRef(%q) accepted; want rejection", tc.ref)
			continue
		}
		if strings.TrimSpace(err.Error()) == "" {
			t.Errorf("ValidateSourceRef(%q) returned an empty reason", tc.ref)
		}
	}
}

func TestAuditSourceRefsCoverageAndIssues(t *testing.T) {
	memories := []domain.Memory{
		attrMem("good", "agent://pi/session/a", "session/b"),
		attrMem("missing"),
		attrMem("partial", "/Users/private/project", "session/ok"),
		attrMem("token", "session/1?token=abc"),
	}
	report := AuditSourceRefs(memories)
	if report.Memories != 4 || report.WithSource != 2 || report.ValidRefs != 3 || report.InvalidRefs != 2 {
		t.Fatalf("unexpected counts: %+v", report)
	}
	if report.Coverage != 0.5 {
		t.Fatalf("coverage = %v, want 0.5", report.Coverage)
	}
	if len(report.Issues) != 3 {
		t.Fatalf("want 3 issues, got %+v", report.Issues)
	}
	if report.Issues[0].MemoryID != "missing" || report.Issues[0].Reason != "missing_source_ref" {
		t.Fatalf("first issue wrong: %+v", report.Issues[0])
	}
	if !strings.Contains(report.Issues[1].Reason, "workspace") {
		t.Fatalf("workspace leak not reported: %+v", report.Issues[1])
	}
	if !strings.Contains(report.Issues[2].Reason, "credential") {
		t.Fatalf("token leak not reported: %+v", report.Issues[2])
	}

	again := AuditSourceRefs(memories)
	if !reflect.DeepEqual(report, again) {
		t.Fatalf("audit not deterministic: %+v vs %+v", report, again)
	}

	empty := AuditSourceRefs(nil)
	if empty.Memories != 0 || empty.Coverage != 0 || len(empty.Issues) != 0 {
		t.Fatalf("empty audit wrong: %+v", empty)
	}
}
