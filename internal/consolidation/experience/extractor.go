// Package experience implements CON-003 Experience Extraction: derive durable
// lessons/experiences from evidence spanning multiple sessions, preserving
// every contributing source reference. It is provider-neutral and deterministic.
package experience

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	core "hippora/internal/core/domain"
)

// Observation is one session-scoped evidence item contributing to an experience.
type Observation struct {
	ID        string        `json:"id"`
	SessionID string        `json:"session_id"`
	MemoryID  core.MemoryID `json:"memory_id"`
	SourceRef string        `json:"source_ref"`
	Content   string        `json:"content"`
}

func (o Observation) Validate() error {
	if strings.TrimSpace(o.ID) == "" {
		return errors.New("observation id is required")
	}
	if strings.TrimSpace(o.SessionID) == "" {
		return errors.New("observation session id is required")
	}
	if o.MemoryID == "" {
		return errors.New("observation memory id is required")
	}
	if strings.TrimSpace(o.SourceRef) == "" {
		return errors.New("observation source ref is required")
	}
	if strings.TrimSpace(o.Content) == "" {
		return errors.New("observation content is required")
	}
	if len(o.Content) > 500 {
		return errors.New("observation content too long: no raw Session payload")
	}
	return nil
}

// Experience is the extracted durable lesson with its full evidence chain.
type Experience struct {
	ID          string          `json:"id"`
	Statement   string          `json:"statement"`
	SessionIDs  []string        `json:"session_ids"`
	MemoryRefs  []core.MemoryID `json:"memory_refs"`
	SourceRefs  []string        `json:"source_refs"`
	Confidence  float64         `json:"confidence"`
	ExtractedAt time.Time       `json:"extracted_at"`
}

// Extract builds an experience only when observations span at least two
// distinct sessions (cross-session requirement) and are independent.
func Extract(ctx context.Context, id, statement string, observations []Observation) (Experience, error) {
	if err := ctx.Err(); err != nil {
		return Experience{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Experience{}, errors.New("experience id is required")
	}
	if strings.TrimSpace(statement) == "" || len(statement) > 500 {
		return Experience{}, errors.New("statement must be non-empty and <=500 chars")
	}
	seenObs := map[string]bool{}
	seenMemory := map[core.MemoryID]bool{}
	sessions := map[string]bool{}
	var refs, memories, sessionIDs []string
	for _, o := range observations {
		if err := o.Validate(); err != nil {
			return Experience{}, err
		}
		if seenObs[o.ID] {
			return Experience{}, fmt.Errorf("duplicate observation %q", o.ID)
		}
		seenObs[o.ID] = true
		if seenMemory[o.MemoryID] {
			return Experience{}, fmt.Errorf("memory %q repeated: not independent evidence", o.MemoryID)
		}
		seenMemory[o.MemoryID] = true
		sessions[o.SessionID] = true
		sessionIDs = append(sessionIDs, o.SessionID)
		memories = append(memories, string(o.MemoryID))
		refs = append(refs, o.SourceRef)
	}
	if len(sessions) < 2 {
		return Experience{}, errors.New("experience requires observations from at least two sessions")
	}
	sort.Strings(sessionIDs)
	sort.Strings(memories)
	sort.Strings(refs)
	confidence := 0.5 + 0.1*float64(len(observations))
	if confidence > 0.95 {
		confidence = 0.95
	}
	return Experience{ID: id, Statement: statement, SessionIDs: uniqueSorted(sessionIDs),
		MemoryRefs: toMemoryIDs(memories), SourceRefs: uniqueSorted(refs),
		Confidence: confidence, ExtractedAt: time.Now().UTC()}, nil
}

func uniqueSorted(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for _, v := range in {
		if len(out) == 0 || out[len(out)-1] != v {
			out = append(out, v)
		}
	}
	return out
}

func toMemoryIDs(in []string) []core.MemoryID {
	out := make([]core.MemoryID, 0, len(in))
	for _, id := range in {
		out = append(out, core.MemoryID(id))
	}
	return out
}
