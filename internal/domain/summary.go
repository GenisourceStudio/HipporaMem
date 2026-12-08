package domain

import "time"

// Summary is a distilled, high-density fact extracted from raw dialogue turns.
// Summaries form a second retrieval layer: searching dense facts avoids the
// semantic dilution that occurs when many filler turns are averaged into one
// vector, while DiaIDs keep every fact traceable to its original evidence.
type Summary struct {
	ID        ID
	OwnerID   string
	AgentID   string
	ProjectID string
	Content   string
	DiaIDs    []string
	CreatedAt time.Time
	UpdatedAt time.Time
}
