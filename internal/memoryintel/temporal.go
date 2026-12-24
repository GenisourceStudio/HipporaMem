package memoryintel

import (
	"errors"
	"fmt"
	"time"

	"hippora/internal/core/domain"
)

// ValidateValidityWindow checks the factual (valid-time) bounds independently
// of Core's system-time CreatedAt/UpdatedAt. Nil bounds are open-ended. A zero
// instant is rejected because it would persist as year 1 and silently change
// AsOf behavior; an inverted window (ValidFrom after ValidUntil) is rejected
// because no instant could ever satisfy it.
func ValidateValidityWindow(from, until *time.Time) error {
	if from != nil && from.IsZero() {
		return errors.New("ValidFrom must not be the zero time")
	}
	if until != nil && until.IsZero() {
		return errors.New("ValidUntil must not be the zero time")
	}
	if from != nil && until != nil && from.After(*until) {
		return fmt.Errorf("ValidFrom %s must not be after ValidUntil %s",
			from.UTC().Format(time.RFC3339), until.UTC().Format(time.RFC3339))
	}
	return nil
}

// ValidateMemoryWindow validates the validity window carried by a Core Memory.
// It is additive: domain.Memory.Validate is intentionally left unchanged.
func ValidateMemoryWindow(m domain.Memory) error {
	if err := ValidateValidityWindow(m.ValidFrom, m.ValidUntil); err != nil {
		return fmt.Errorf("memory %q: %w", m.ID, err)
	}
	return nil
}

// ResolveCurrentFacts answers "which fact is current at asOf" for a batch of
// Memories. It is an add-on to Core's RetrievalInput.AsOf filter:
//
//  1. A Memory is eligible at asOf when ValidFrom <= asOf <= ValidUntil,
//     with nil bounds treated as open-ended (same rule as Core's filter).
//  2. Eligible Memories that share a FactKey are alternative versions of one
//     fact slot. The one with the latest ValidFrom wins (nil = oldest), so a
//     dated replacement supersedes the open-ended original.
//  3. Remaining ties break on UpdatedAt and then ID, making the answer
//     reproducible offline. Both candidate versions are preserved in Core;
//     this helper only selects the view, it never deletes or rewrites one.
func ResolveCurrentFacts(memories []domain.Memory, asOf time.Time) []domain.Memory {
	groups := map[string]candidate{}
	order := 0
	for _, m := range memories {
		if !validityIncludes(m, asOf) {
			continue
		}
		key := FactKey(m)
		current, exists := groups[key]
		if !exists {
			groups[key] = candidate{memory: m, order: order}
			order++
			continue
		}
		if newerVersion(m, current.memory) {
			groups[key] = candidate{memory: m, order: current.order}
		}
	}
	out := make([]candidate, 0, len(groups))
	for _, c := range groups {
		out = append(out, c)
	}
	sortCandidates(out)
	result := make([]domain.Memory, 0, len(out))
	for _, c := range out {
		result = append(result, c.memory)
	}
	return result
}

type candidate struct {
	memory domain.Memory
	order  int
}

func newerVersion(candidate, current domain.Memory) bool {
	cFrom, curFrom := validityStart(candidate), validityStart(current)
	if !cFrom.Equal(curFrom) {
		return cFrom.After(curFrom)
	}
	if !candidate.UpdatedAt.Equal(current.UpdatedAt) {
		return candidate.UpdatedAt.After(current.UpdatedAt)
	}
	return candidate.ID > current.ID
}

func validityStart(m domain.Memory) time.Time {
	if m.ValidFrom == nil {
		return time.Time{}
	}
	return m.ValidFrom.UTC()
}

func sortCandidates(candidates []candidate) {
	for i := 1; i < len(candidates); i++ {
		for j := i; j > 0 && candidates[j].order < candidates[j-1].order; j-- {
			candidates[j], candidates[j-1] = candidates[j-1], candidates[j]
		}
	}
}
