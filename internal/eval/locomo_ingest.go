package eval

import (
	"fmt"

	"hippora/internal/domain"
)

// LoCoMo ingestion mapping (docs 18 §5.2).
//
// LoCoMo is a two-speaker conversation. We map each conversation to one
// ProjectID (the sample_id) and each speaker to a distinct AgentID, reusing
// Hippora's scope isolation (docs 09 §11). Every dialogue turn becomes one
// seed memory whose content is "<speaker>: <text>", with the turn's dia_id as
// the source reference so QA evidence (a list of dia_ids) can be traced back.
//
// This is the offline ingestion path (pure-text, no LLM extraction); the full
// LLM formation path via IngestService.Ingest is deferred to a later step
// (docs 18 §9 step 3 note).

// LoCoMoAgentID builds the AgentID for one speaker of a conversation.
func LoCoMoAgentID(sampleID, speaker string) string {
	return fmt.Sprintf("%s/%s", sampleID, speaker)
}

// LoCoMoProjectID returns the ProjectID for a conversation (its sample_id).
func LoCoMoProjectID(sampleID string) string {
	return sampleID
}

// LoCoMoIngestSeeds converts a parsed conversation into seed memories for the
// offline ingestion path. Each turn yields one memory scoped to its speaker.
//
// The memory ID is "<sample_id>:<dia_id>" (globally unique, since dia_id alone
// repeats across conversations); the turn's dia_id is also kept in Metadata so
// QA evidence (a list of dia_ids) can be traced back to the exact memory.
func LoCoMoIngestSeeds(c LoCoMoConversation) []SeedMemory {
	seeds := make([]SeedMemory, 0)
	for _, sess := range c.Sessions {
		for _, turn := range sess.Turns {
			seeds = append(seeds, SeedMemory{
				ID:              domain.ID(LoCoMoMemoryID(c.SampleID, turn.DiaID)),
				Content:         turnContent(turn),
				CognitiveType:   "episodic",
				ContentCategory: "conversation_turn",
				AgentID:         LoCoMoAgentID(c.SampleID, turn.Speaker),
				ProjectID:       LoCoMoProjectID(c.SampleID),
				Metadata:        map[string]any{"dia_id": turn.DiaID},
			})
		}
	}
	return seeds
}

// turnContent renders a dialogue turn as memory text.
//
// The BLIP image caption is deliberately EXCLUDED. Measured effect of including
// it: conv-26 dropped 65.13% -> 39.47% and conv-30 85.19% -> 53.09%. The
// captions are machine-generated descriptions of shared pictures and are
// frequently unrelated to the surrounding dialogue (a turn about LGBTQ stories
// carries the caption "a photo of a dog walking past a wall with a painting of
// a woman"), so they dilute the embedding and push the real evidence out of the
// top-K. The caption remains parsed on LoCoMTurn for experiments, but is not
// ingested by default (docs 18 §10.9).
func turnContent(turn LoCoMoTurn) string {
	return fmt.Sprintf("%s: %s", turn.Speaker, turn.Text)
}

// LoCoMoMemoryID builds the globally-unique memory ID for one turn.
func LoCoMoMemoryID(sampleID, diaID string) string {
	return fmt.Sprintf("%s:%s", sampleID, diaID)
}
