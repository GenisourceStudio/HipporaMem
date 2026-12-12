package domain

import (
	"errors"
	"math"
)

type MemoryCandidate struct {
	Type string
	Content string
	Confidence float64
	Importance float64
	Tags []string
	Entities []string
	Metadata map[string]string
	SourceRefs []string
}

func (c MemoryCandidate) Validate() error {
	if c.Type == "" { return errors.New("memory candidate type is required") }
	if c.Content == "" { return errors.New("memory candidate content is required") }
	if math.IsNaN(c.Confidence) || math.IsInf(c.Confidence,0) || c.Confidence < 0 || c.Confidence > 1 {
		return errors.New("candidate confidence must be within [0,1]")
	}
	if math.IsNaN(c.Importance) || math.IsInf(c.Importance,0) || c.Importance < 0 || c.Importance > 1 {
		return errors.New("candidate importance must be within [0,1]")
	}
	return nil
}

type MemoryExtractionRequest struct {
	Instruction string
	EventType string
	Actor string
	Content string
	Metadata map[string]string
}
