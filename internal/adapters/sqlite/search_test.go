package sqlite

import (
	"context"
	"testing"
	"time"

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
	// Default filter: args start with the three "current" statuses
	// (active, candidate, pending_review).
	if len(args) < 3 {
		t.Fatalf("args too short: %v", args)
	}
	if args[0] != string(domain.StatusActive) || args[1] != string(domain.StatusCandidate) || args[2] != string(domain.StatusPendingReview) {
		t.Errorf("first args should be active/candidate/pending_review, got %v", args[:3])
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


// TestExactIDSearchHonorsScopeAndLifecycle verifies that the fast exact-ID
// route cannot bypass the filters applied by FTS and bigram retrieval.
func TestExactIDSearchHonorsScopeAndLifecycle(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	m := &domain.Memory{
		ID: domain.ID("exact-scope-memory"),
		AgentID: "agent-a", ProjectID: "project-a",
		Content: "scope protected memory", NormalizedContent: "scope protected memory",
		CognitiveType: "semantic", ContentCategory: "project_fact",
		Status: domain.StatusActive, CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, m); err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		filter domain.SearchFilter
		want int
	}{
		{"matching scope", domain.SearchFilter{AgentID:"agent-a", ProjectID:"project-a"}, 1},
		{"another agent in shared project", domain.SearchFilter{AgentID:"agent-b", ProjectID:"project-a"}, 1},
		{"wrong project", domain.SearchFilter{AgentID:"agent-a", ProjectID:"project-b"}, 0},
		{"wrong category", domain.SearchFilter{ContentCategories: []domain.ContentCategory{"user_preference"}}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.Memories().Search(ctx, m.ID.String(), tc.filter, 10)
			if err != nil { t.Fatal(err) }
			if len(got) != tc.want { t.Fatalf("got %d results, want %d", len(got), tc.want) }
		})
	}
}

// TestSearchAsOfBindsBothValidityPredicates guards the two timestamp
// placeholders used by the validity-window filter.
func TestSearchAsOfBindsBothValidityPredicates(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	m := &domain.Memory{
		ID: domain.ID("asof-memory"),
		AgentID: "agent-a", ProjectID: "project-a",
		Content: "temporal memory", NormalizedContent: "temporal memory",
		CognitiveType: "semantic", ContentCategory: "project_fact",
		Status: domain.StatusActive, CurrentVersion: 1,
		ValidFrom: &from, ValidUntil: &until,
	}
	if err := store.Memories().Create(ctx, m); err != nil { t.Fatal(err) }
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	got, err := store.Memories().Search(ctx, "temporal", domain.SearchFilter{AgentID: "agent-a", ProjectID: "project-a", AsOf: &asOf}, 10)
	if err != nil { t.Fatalf("search with AsOf: %v", err) }
	if len(got) != 1 { t.Fatalf("got %d results, want 1", len(got)) }
}


func TestMemoryUpdateKeepsFTSIndexInSync(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	m := &domain.Memory{
		ID: domain.ID("fts-update-memory"),
		Content: "the obsolete phrase appears here",
		NormalizedContent: "the obsolete phrase appears here",
		CognitiveType: "semantic",
		ContentCategory: "project_fact",
		Status: domain.StatusActive,
		CurrentVersion: 1,
	}
	if err := store.Memories().Create(ctx, m); err != nil {
		t.Fatalf("create memory: %v", err)
	}

	m.Content = "the replacement phrase appears here"
	m.NormalizedContent = "the replacement phrase appears here"
	m.CurrentVersion++
	if err := store.Memories().Update(ctx, m); err != nil {
		t.Fatalf("update memory: %v", err)
	}

	oldResults, err := store.Memories().Search(ctx, "obsolete phrase", domain.SearchFilter{}, 10)
	if err != nil {
		t.Fatalf("search old content: %v", err)
	}
	if len(oldResults) != 0 {
		t.Fatalf("old content remains searchable after update: %+v", oldResults)
	}

	newResults, err := store.Memories().Search(ctx, "replacement phrase", domain.SearchFilter{}, 10)
	if err != nil {
		t.Fatalf("search new content: %v", err)
	}
	if len(newResults) != 1 || newResults[0].Memory.ID != m.ID {
		t.Fatalf("updated content not found in FTS index: %+v", newResults)
	}
}
