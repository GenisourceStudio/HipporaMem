// Package summary implements CON-004 Project Summary: a deterministic,
// source-consistent summary of canonical project memories that can be updated
// incrementally from a previous summary plus the changed memory IDs.
//
// It is deliberately provider-neutral. Statements are bounded, whitespace-
// normalised projections of canonical Memory content with their source refs;
// raw session transcripts are never copied into this structure. Every
// statement is keyed by the Memory it came from, so a change to a source
// Memory can be applied without re-reading the rest of the project.
package summary

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	core "hippora/internal/core/domain"
)

// MaxStatementChars bounds a single statement. It prevents a raw session of
// arbitrary length from being copied into the project summary.
const MaxStatementChars = 240

// Statement is one source-backed project fact. Text is a derived projection of
// a canonical Memory; SourceRefs are that Memory's canonical source refs.
type Statement struct {
	ID         string        `json:"id"`
	Text       string        `json:"text"`
	MemoryID   core.MemoryID `json:"memory_id"`
	SourceRefs []string      `json:"source_refs"`
}

// Summary is the aggregate project summary. Fingerprint excludes Version and
// UpdatedAt so two independently built summaries of the same facts compare
// equal; ID is stable for a given project scope across versions.
type Summary struct {
	ID          string      `json:"id"`
	Scope       core.Scope  `json:"scope"`
	Version     int64       `json:"version"`
	Statements  []Statement `json:"statements"`
	SourceRefs  []string    `json:"source_refs"`
	Fingerprint string      `json:"fingerprint"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

func (s Summary) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return errors.New("project summary id is required")
	}
	if err := s.Scope.Validate(); err != nil {
		return fmt.Errorf("invalid project summary scope: %w", err)
	}
	if s.Scope.Type != core.ScopeProject {
		return errors.New("project summary requires a project scope")
	}
	if s.Version < 1 {
		return errors.New("project summary version must be at least 1")
	}
	if s.UpdatedAt.IsZero() {
		return errors.New("project summary update time is required")
	}

	seenStatement := make(map[string]struct{}, len(s.Statements))
	seenMemory := make(map[core.MemoryID]struct{}, len(s.Statements))
	union := make([]string, 0, len(s.Statements))
	for i, statement := range s.Statements {
		if strings.TrimSpace(statement.ID) == "" {
			return fmt.Errorf("statement %d has no id", i)
		}
		if _, exists := seenStatement[statement.ID]; exists {
			return fmt.Errorf("duplicate statement id %q", statement.ID)
		}
		seenStatement[statement.ID] = struct{}{}
		if i > 0 && s.Statements[i-1].ID >= statement.ID {
			return errors.New("summary statements must be sorted by id")
		}
		if statement.MemoryID == "" {
			return fmt.Errorf("statement %q has no memory id", statement.ID)
		}
		if _, exists := seenMemory[statement.MemoryID]; exists {
			return fmt.Errorf("duplicate statement memory %q", statement.MemoryID)
		}
		seenMemory[statement.MemoryID] = struct{}{}
		if strings.TrimSpace(statement.Text) == "" {
			return fmt.Errorf("statement %q has empty text", statement.ID)
		}
		if utf8.RuneCountInString(statement.Text) > MaxStatementChars {
			return fmt.Errorf("statement %q exceeds %d characters: no raw session copy", statement.ID, MaxStatementChars)
		}
		if len(statement.SourceRefs) == 0 {
			return fmt.Errorf("statement %q has no source refs", statement.ID)
		}
		union = append(union, statement.SourceRefs...)
	}
	expectedRefs := sortedUniqueStrings(union)
	if !equalStringSlices(expectedRefs, s.SourceRefs) {
		return errors.New("summary source refs must be the sorted union of statement source refs")
	}
	fingerprint, err := s.ComputeFingerprint()
	if err != nil {
		return fmt.Errorf("compute summary fingerprint: %w", err)
	}
	if fingerprint != s.Fingerprint {
		return errors.New("summary fingerprint does not match its statements")
	}
	return nil
}

// ComputeFingerprint digests the scope and statement set only.
func (s Summary) ComputeFingerprint() (string, error) {
	statements := append([]Statement(nil), s.Statements...)
	for i := range statements {
		statements[i].SourceRefs = append([]string(nil), statements[i].SourceRefs...)
	}
	sort.Slice(statements, func(i, j int) bool { return statements[i].ID < statements[j].ID })
	payload := struct {
		Scope      core.Scope
		Statements []Statement
	}{Scope: s.Scope, Statements: statements}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode project summary fingerprint: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// MemoryIDs returns the sorted Memory IDs contributing to the summary.
func (s Summary) MemoryIDs() []core.MemoryID {
	ids := make([]core.MemoryID, 0, len(s.Statements))
	for _, statement := range s.Statements {
		ids = append(ids, statement.MemoryID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return dedupeMemoryIDs(ids)
}

// Diff describes an incremental change keyed by contributing Memory ID.
type Diff struct {
	Added   []core.MemoryID `json:"added"`
	Removed []core.MemoryID `json:"removed"`
	Changed []core.MemoryID `json:"changed"`
}

// DiffSummaries reports which project memories were added, removed, or had
// their derived statement revised between two versions.
func DiffSummaries(before, after Summary) Diff {
	beforeByID := make(map[core.MemoryID]Statement, len(before.Statements))
	afterByID := make(map[core.MemoryID]Statement, len(after.Statements))
	for _, statement := range before.Statements {
		beforeByID[statement.MemoryID] = statement
	}
	for _, statement := range after.Statements {
		afterByID[statement.MemoryID] = statement
	}
	var diff Diff
	for id, statement := range afterByID {
		existing, ok := beforeByID[id]
		if !ok {
			diff.Added = append(diff.Added, id)
			continue
		}
		if existing.ID != statement.ID || existing.Text != statement.Text || !equalStringSlices(existing.SourceRefs, statement.SourceRefs) {
			diff.Changed = append(diff.Changed, id)
		}
	}
	for id := range beforeByID {
		if _, ok := afterByID[id]; !ok {
			diff.Removed = append(diff.Removed, id)
		}
	}
	sort.Slice(diff.Added, func(i, j int) bool { return diff.Added[i] < diff.Added[j] })
	sort.Slice(diff.Removed, func(i, j int) bool { return diff.Removed[i] < diff.Removed[j] })
	sort.Slice(diff.Changed, func(i, j int) bool { return diff.Changed[i] < diff.Changed[j] })
	return diff
}

func sortedUniqueStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	result := out[:0]
	for _, value := range out {
		if len(result) == 0 || result[len(result)-1] != value {
			result = append(result, value)
		}
	}
	return result
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func dedupeMemoryIDs(ids []core.MemoryID) []core.MemoryID {
	out := ids[:0]
	for _, id := range ids {
		if len(out) == 0 || out[len(out)-1] != id {
			out = append(out, id)
		}
	}
	return out
}
