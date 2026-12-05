package sqlite

import (
	"testing"

	"hippora/internal/domain"
)

func TestToFTSQuery(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"pure ascii", "SQLite", `"SQLite"`},
		{"multi ascii", "SQLite database", `"SQLite" OR "database"`},
		{"pure cjk 3 chars", "数据库", `"数据库"`},
		{"cjk 2 chars", "隔离", ""},
		{"mixed ascii cjk", "Hippora 使用 SQLite", `"Hippora" OR "SQLite"`},
		{"empty", "   ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := toFTSQuery(tc.in); got != tc.want {
				t.Errorf("toFTSQuery(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsASCII(t *testing.T) {
	if !isASCII("hello") {
		t.Error("hello should be ASCII")
	}
	if isASCII("中文") {
		t.Error("中文 should not be ASCII")
	}
}

func TestQuoteFTS(t *testing.T) {
	if got := quoteFTS(`a"b`); got != `"a""b"` {
		t.Errorf("quoteFTS = %q", got)
	}
}

func TestBuildFilter(t *testing.T) {
	f := domain.SearchFilter{AgentID: "a", ProjectID: "p"}
	where, args := buildFilter(f)
	if where == "" {
		t.Error("expected non-empty where clause")
	}
	// Should contain status + scope clauses.
	for _, want := range []string{"status", "agent_id", "project_id"} {
		if !containsStr(where, want) {
			t.Errorf("where clause missing %q: %q", want, where)
		}
	}
	// Args should start with the two lifecycle exclusions (deleted, archived).
	if len(args) < 2 {
		t.Fatalf("args too short: %v", args)
	}
	if args[0] != string(domain.StatusDeleted) || args[1] != string(domain.StatusArchived) {
		t.Errorf("first args should be deleted+archived, got %v", args[:2])
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || containsSub(s, sub))
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
