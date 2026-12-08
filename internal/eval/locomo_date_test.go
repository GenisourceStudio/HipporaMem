package eval

import "testing"

func TestSessionDate(t *testing.T) {
	c := LoCoMoConversation{
		SampleID: "conv-x",
		Sessions: []LoCoMoSession{
			{Num: 1, DateTime: "8 May 2022"},
			{Num: 7, DateTime: "3 April 2023"},
		},
	}

	cases := []struct{ diaID, want string }{
		{"D1:3", "8 May 2022"},
		{"D7:12", "3 April 2023"},
		{"D2:1", ""},  // session 2 has no date
		{"DX:1", ""},  // malformed
		{"", ""},      // empty
		{"D:1", ""},   // no session number
	}
	for _, tc := range cases {
		if got := c.SessionDate(tc.diaID); got != tc.want {
			t.Errorf("SessionDate(%q) = %q, want %q", tc.diaID, got, tc.want)
		}
	}
}

func TestSessionNumFromDiaID(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"D1:1", 1, true},
		{"D12:34", 12, true},
		{"D3:2", 3, true},
		{"d1:1", 0, false},  // lowercase
		{"D1", 0, false},    // no turn
		{"Dx:1", 0, false},  // non-numeric
		{"", 0, false},      // empty
	}
	for _, tc := range cases {
		got, ok := sessionNumFromDiaID(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("sessionNumFromDiaID(%q) = (%d,%v), want (%d,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// TestDateRange verifies the conversation-wide timeline used as an anchor.
func TestDateRange(t *testing.T) {
	c := LoCoMoConversation{
		Sessions: []LoCoMoSession{
			{Num: 1, DateTime: "8 May 2022"},
			{Num: 2, DateTime: ""},           // skipped
			{Num: 3, DateTime: "20 Oct 2023"},
		},
	}
	if got := c.DateRange(); got != "8 May 2022 — 20 Oct 2023" {
		t.Errorf("DateRange() = %q", got)
	}

	single := LoCoMoConversation{Sessions: []LoCoMoSession{{Num: 1, DateTime: "1 Jan 2023"}}}
	if got := single.DateRange(); got != "1 Jan 2023" {
		t.Errorf("single-session DateRange() = %q", got)
	}

	empty := LoCoMoConversation{Sessions: []LoCoMoSession{{Num: 1}}}
	if got := empty.DateRange(); got != "" {
		t.Errorf("empty DateRange() = %q", got)
	}
}
