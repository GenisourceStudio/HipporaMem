package memoryintel

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"hippora/internal/core/domain"
)

func temporalMem(id, typ, content string, from, until *time.Time, entities ...string) domain.Memory {
	t := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return domain.Memory{
		ID: domain.MemoryID(id), Type: typ, Content: content,
		Scope:    domain.Scope{Type: domain.ScopeProject, ID: "p1"},
		Entities: entities, Importance: 0.7, Confidence: 0.8,
		Status: domain.MemoryActive, ValidFrom: from, ValidUntil: until,
		CreatedAt: t, UpdatedAt: t,
	}
}

func TestValidateValidityWindowRejectsInvertedAndZeroBounds(t *testing.T) {
	early := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	late := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)

	cases := []struct {
		name    string
		from    *time.Time
		until   *time.Time
		wantErr string
	}{
		{name: "open ended"},
		{name: "lower bound only", from: &early},
		{name: "upper bound only", until: &late},
		{name: "instant window", from: &late, until: &late},
		{name: "inverted window", from: &late, until: &early, wantErr: "must not be after"},
		{name: "zero from", from: timePtr(time.Time{}), wantErr: "zero time"},
		{name: "zero until", until: timePtr(time.Time{}), wantErr: "zero time"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateValidityWindow(tc.from, tc.until)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	bad := temporalMem("bad", TypeProjectFact, "bad window", &late, &early)
	if err := ValidateMemoryWindow(bad); err == nil || !strings.Contains(err.Error(), string(bad.ID)) {
		t.Fatalf("ValidateMemoryWindow must identify the memory: %v", err)
	}
}

// TestResolveCurrentFactsSelectsCurrentFactByValidTime documents the MEM-006
// contract with an explicit timeline:
//
//	2020 ── SQLite (valid until 2022) ── PostgreSQL (from 2022, open) ── CockroachDB (from 2025)
//
// At 2021 the SQLite version is current; at 2023 PostgreSQL supersedes it;
// at 2025 the dated CockroachDB version takes over. The unrelated Bob fact is
// in a different slot and survives every point in time. Core keeps all
// versions; this helper only chooses the point-in-time view.
func TestResolveCurrentFactsSelectsCurrentFactByValidTime(t *testing.T) {
	y2020 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	y2022 := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	y2025 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	old := temporalMem("alice-old", TypeProjectFact, "Alice uses SQLite.", &y2020, &y2022, "Alice")
	current := temporalMem("alice-current", TypeProjectFact, "Alice uses PostgreSQL.", &y2022, nil, "Alice")
	future := temporalMem("alice-future", TypeProjectFact, "Alice uses CockroachDB.", &y2025, nil, "Alice")
	unrelated := temporalMem("bob-pref", TypeUserPreference, "Bob prefers tea.", nil, nil, "Bob")
	all := []domain.Memory{future, unrelated, old, current} // deliberately unsorted

	cases := []struct {
		name     string
		asOf     time.Time
		want     string
		wantSize int
	}{
		{name: "before any dated fact", asOf: time.Date(2019, 6, 1, 0, 0, 0, 0, time.UTC), want: "bob-pref", wantSize: 1},
		{name: "old version", asOf: time.Date(2021, 6, 1, 0, 0, 0, 0, time.UTC), want: "alice-old", wantSize: 2},
		{name: "boundary belongs to replacement", asOf: y2022, want: "alice-current", wantSize: 2},
		{name: "current version", asOf: time.Date(2023, 6, 1, 0, 0, 0, 0, time.UTC), want: "alice-current", wantSize: 2},
		{name: "future version", asOf: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), want: "alice-future", wantSize: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveCurrentFacts(all, tc.asOf)
			if len(got) != tc.wantSize {
				t.Fatalf("want %d current facts, got %+v", tc.wantSize, got)
			}
			ids := map[domain.MemoryID]bool{}
			for _, m := range got {
				ids[m.ID] = true
			}
			if !ids[domain.MemoryID(tc.want)] || !ids[unrelated.ID] {
				t.Fatalf("asOf %s: want %q and bob-pref, got %v", tc.asOf, tc.want, ids)
			}
			// Output order is stable across runs.
			again := ResolveCurrentFacts(all, tc.asOf)
			gotIDs, againIDs := []domain.MemoryID{}, []domain.MemoryID{}
			for _, m := range got {
				gotIDs = append(gotIDs, m.ID)
			}
			for _, m := range again {
				againIDs = append(againIDs, m.ID)
			}
			if !reflect.DeepEqual(gotIDs, againIDs) {
				t.Fatalf("not deterministic: %+v vs %+v", got, again)
			}
		})
	}
}

func TestResolveCurrentFactsKeepsOnlyOneWinnerPerSlot(t *testing.T) {
	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	a := temporalMem("tie-a", TypeProjectFact, "Alice uses SQLite.", &from, nil, "Alice")
	b := temporalMem("tie-b", TypeProjectFact, "Alice uses SQLite.", &from, nil, "Alice")
	got := ResolveCurrentFacts([]domain.Memory{a, b}, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	if len(got) != 1 || got[0].ID != "tie-b" {
		t.Fatalf("deterministic tie-break failed: %+v", got)
	}
}
