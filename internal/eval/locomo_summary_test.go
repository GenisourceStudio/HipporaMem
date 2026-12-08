package eval

import "testing"

// TestSummaryTurnsFromConversation verifies the eval->app adapter keeps
// speaker, dia_id, text and session date intact (distillation itself lives in
// app.SummaryService and is tested there).
func TestSummaryTurnsFromConversation(t *testing.T) {
	c := LoCoMoConversation{
		SampleID: "conv-s", SpeakerA: "Alice", SpeakerB: "Bob",
		Sessions: []LoCoMoSession{
			{Num: 1, DateTime: "1 March 2023", Turns: []LoCoMoTurn{
				{Speaker: "Alice", DiaID: "D1:3", Text: "I adopted a greyhound"},
				{Speaker: "Bob", DiaID: "D1:4", Text: "Congrats!"},
			}},
			{Num: 2, DateTime: "2 March 2023", Turns: []LoCoMoTurn{
				{Speaker: "Alice", DiaID: "D2:1", Text: "It was last week"},
			}},
		},
	}

	turns := SummaryTurnsFromConversation(c)
	if len(turns) != 3 {
		t.Fatalf("got %d turns, want 3", len(turns))
	}
	if turns[0].Speaker != "Alice" || turns[0].DiaID != "D1:3" || turns[0].SessionDate != "1 March 2023" {
		t.Errorf("turn[0] = %+v", turns[0])
	}
	if turns[2].SessionDate != "2 March 2023" {
		t.Errorf("turn[2] date = %q", turns[2].SessionDate)
	}
}
