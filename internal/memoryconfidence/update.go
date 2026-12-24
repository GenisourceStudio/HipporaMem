// Package memoryconfidence implements evidence-based confidence updates for
// Core Memories (MEM-007). It deliberately avoids naive "repeat count"
// increments: repeated claims with the same source/evidence fingerprint do
// not increase confidence; only distinct supporting or contradicting evidence
// moves it. Contradictions reduce confidence and are capped.
package memoryconfidence

import (
	"errors"
	"math"
)

// Evidence is one independent observation about a Memory fact.
type Evidence struct {
	// ID must uniquely identify the evidence (source event / observation).
	// Two records with the same ID are treated as the same evidence and do
	// not accumulate confidence.
	ID string
	// Supports is true when the evidence corroborates the Memory, false when
	// it contradicts it.
	Supports bool
	// Strength is optional evidence strength in [0,1]; default 0.5.
	Strength float64
}

// UpdateResult is the new confidence plus an explanation.
type UpdateResult struct {
	Confidence        float64 `json:"confidence"`
	Delta             float64 `json:"delta"`
	Supporting        int     `json:"supporting"`
	Contradicting     int     `json:"contradicting"`
	IgnoredDuplicates int     `json:"ignored_duplicates"`
}

// Update applies evidence to a current confidence in [0,1].
//
// Model: each distinct supporting evidence moves confidence toward 1 by
// step = 0.15 * strength; each distinct contradicting evidence moves it
// toward 0 by step = 0.25 * strength. Multiple items compose multiplicatively
// (a saturating evidence pool), never additively by count.
func Update(current float64, evidence []Evidence) (UpdateResult, error) {
	if math.IsNaN(current) || math.IsInf(current, 0) || current < 0 || current > 1 {
		return UpdateResult{}, errors.New("current confidence must be within [0,1]")
	}
	result := UpdateResult{Confidence: current}
	seen := map[string]bool{}
	for _, e := range evidence {
		if e.ID == "" {
			return UpdateResult{}, errors.New("evidence ID is required")
		}
		if seen[e.ID] {
			result.IgnoredDuplicates++
			continue
		}
		seen[e.ID] = true
		strength := e.Strength
		if strength == 0 {
			strength = 0.5
		}
		if math.IsNaN(strength) || math.IsInf(strength, 0) || strength < 0 || strength > 1 {
			return UpdateResult{}, errors.New("evidence strength must be within [0,1]")
		}
		if e.Supports {
			result.Supporting++
			result.Confidence += (1 - result.Confidence) * 0.15 * strength
		} else {
			result.Contradicting++
			result.Confidence -= result.Confidence * 0.25 * strength
		}
	}
	if result.Confidence < 0 {
		result.Confidence = 0
	}
	if result.Confidence > 1 {
		result.Confidence = 1
	}
	result.Delta = result.Confidence - current
	return result, nil
}
