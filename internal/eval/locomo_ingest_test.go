package eval

import "testing"

func TestLoCoMoIngestSeeds(t *testing.T) {
	c := LoCoMoConversation{
		SampleID: "conv-26",
		SpeakerA: "Caroline",
		SpeakerB: "Melanie",
		Sessions: []LoCoMoSession{
			{Num: 1, DateTime: "2022-12-10", Turns: []LoCoMoTurn{
				{Speaker: "Caroline", DiaID: "D1:1", Text: "hi"},
				{Speaker: "Melanie", DiaID: "D1:2", Text: "hello"},
			}},
			{Num: 2, DateTime: "2022-12-11", Turns: []LoCoMoTurn{
				{Speaker: "Caroline", DiaID: "D2:1", Text: "bye"},
			}},
		},
	}

	seeds := LoCoMoIngestSeeds(c)
	if len(seeds) != 3 {
		t.Fatalf("want 3 seeds, got %d", len(seeds))
	}

	// Speaker → AgentID mapping (docs 18 §5.2).
	if seeds[0].AgentID != "conv-26/Caroline" {
		t.Errorf("seed[0].AgentID = %q", seeds[0].AgentID)
	}
	if seeds[1].AgentID != "conv-26/Melanie" {
		t.Errorf("seed[1].AgentID = %q", seeds[1].AgentID)
	}
	if seeds[0].ProjectID != "conv-26" || seeds[1].ProjectID != "conv-26" {
		t.Errorf("ProjectID = %q / %q", seeds[0].ProjectID, seeds[1].ProjectID)
	}

	// Memory IDs are globally unique and embed the dia_id.
	if string(seeds[0].ID) != "conv-26:D1:1" {
		t.Errorf("seed[0].ID = %q", seeds[0].ID)
	}
	if string(seeds[2].ID) != "conv-26:D2:1" {
		t.Errorf("seed[2].ID = %q", seeds[2].ID)
	}

	// Content is "<speaker>: <text>".
	if seeds[0].Content != "Caroline: hi" {
		t.Errorf("seed[0].Content = %q", seeds[0].Content)
	}

	// dia_id kept in Metadata for evidence tracing.
	if seeds[0].Metadata["dia_id"] != "D1:1" {
		t.Errorf("seed[0].Metadata = %v", seeds[0].Metadata)
	}
}

func TestLoCoMoMemoryIDUniqueAcrossConversations(t *testing.T) {
	// Same dia_id in two conversations must map to distinct memory IDs.
	a := LoCoMoMemoryID("conv-26", "D1:1")
	b := LoCoMoMemoryID("conv-30", "D1:1")
	if a == b {
		t.Errorf("memory IDs collide: %q", a)
	}
	if a != "conv-26:D1:1" || b != "conv-30:D1:1" {
		t.Errorf("IDs = %q / %q", a, b)
	}
}
