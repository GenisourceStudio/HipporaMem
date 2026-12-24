// Package abstraction implements CON-006 Knowledge Abstraction: derive a
// higher-level knowledge statement from multiple independent evidence items,
// preserving the exact evidence chain and guarding against over-generalization
// (a statement broader than what its evidence supports).
package abstraction

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	core "hippora/internal/core/domain"
)

// Evidence is one source observation supporting an abstraction.
type Evidence struct {
	ID        string        `json:"id"`
	MemoryID  core.MemoryID `json:"memory_id"`
	SourceRef string        `json:"source_ref"`
	Claim     string        `json:"claim"`
	ScopeID   string        `json:"scope_id"`
}

func (e Evidence) Validate() error {
	if strings.TrimSpace(e.ID) == "" {
		return errors.New("evidence id is required")
	}
	if e.MemoryID == "" {
		return errors.New("evidence memory id is required")
	}
	if strings.TrimSpace(e.SourceRef) == "" {
		return errors.New("evidence source ref is required")
	}
	if strings.TrimSpace(e.Claim) == "" {
		return errors.New("evidence claim is required")
	}
	if len(e.Claim) > 200 {
		return errors.New("evidence claim too long: no raw Session content")
	}
	return nil
}

// Abstraction is the derived knowledge with its supporting evidence chain.
type Abstraction struct {
	ID          string    `json:"id"`
	Statement   string    `json:"statement"`
	ScopeID     string    `json:"scope_id"`
	EvidenceIDs []string  `json:"evidence_ids"` // ordered chain, stable
	Confidence  float64   `json:"confidence"`
	CreatedAt   time.Time `json:"created_at"`
}

// Derive builds a guarded abstraction from evidence. It rejects:
//   - fewer than MinEvidence independent items (default 2)
//   - duplicate evidence IDs / Memory IDs (repetition is not independence)
//   - evidence from outside the claimed scope
//   - an empty statement or one that looks broader than the evidence (contains
//     universal quantifiers when evidence is only from a few cases)
func Derive(id, statement, scopeID string, evidence []Evidence, minEvidence int) (Abstraction, error) {
	if strings.TrimSpace(id) == "" {
		return Abstraction{}, errors.New("abstraction id is required")
	}
	if strings.TrimSpace(statement) == "" || len(statement) > 500 {
		return Abstraction{}, errors.New("statement must be non-empty and <=500 chars")
	}
	if minEvidence <= 0 {
		minEvidence = 2
	}
	if len(evidence) < minEvidence {
		return Abstraction{}, fmt.Errorf("need at least %d independent evidence items, got %d", minEvidence, len(evidence))
	}

	seenID := map[string]bool{}
	seenMemory := map[core.MemoryID]bool{}
	ids := make([]string, 0, len(evidence))
	for _, e := range evidence {
		if err := e.Validate(); err != nil {
			return Abstraction{}, err
		}
		if seenID[e.ID] {
			return Abstraction{}, fmt.Errorf("duplicate evidence id %q", e.ID)
		}
		seenID[e.ID] = true
		if seenMemory[e.MemoryID] {
			return Abstraction{}, fmt.Errorf("evidence memory %q repeated: not independent", e.MemoryID)
		}
		seenMemory[e.MemoryID] = true
		if e.ScopeID != scopeID {
			return Abstraction{}, fmt.Errorf("evidence %q outside claimed scope", e.ID)
		}
		ids = append(ids, e.ID)
	}
	sort.Strings(ids)

	// Over-generalization guard: universal assertions need broad evidence.
	lower := strings.ToLower(statement)
	if strings.Contains(lower, "always") || strings.Contains(lower, "never") || strings.Contains(lower, "all ") {
		if len(evidence) < 3 {
			return Abstraction{}, errors.New("universal statement requires at least 3 independent evidence items")
		}
	}

	// Confidence grows with independent evidence but never reaches 1.0.
	confidence := 0.5 + 0.1*float64(len(evidence))
	if confidence > 0.95 {
		confidence = 0.95
	}
	return Abstraction{ID: id, Statement: statement, ScopeID: scopeID, EvidenceIDs: ids, Confidence: confidence, CreatedAt: time.Now().UTC()}, nil
}

// Verify checks that an abstraction still matches a supplied evidence set.
func Verify(a Abstraction, evidence []Evidence) error {
	byID := map[string]Evidence{}
	for _, e := range evidence {
		byID[e.ID] = e
	}
	if len(byID) < len(a.EvidenceIDs) {
		return errors.New("evidence set is missing items")
	}
	for _, id := range a.EvidenceIDs {
		if _, ok := byID[id]; !ok {
			return fmt.Errorf("missing evidence %q", id)
		}
	}
	return nil
}
