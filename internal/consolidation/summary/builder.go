package summary

import (
	"context"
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

// Source supplies canonical project memories by ID. Missing IDs are treated as
// deleted: they simply produce no statement. Implementations must not return
// raw session transcripts; only canonical Memory aggregates belong here.
type Source interface {
	Memories(ctx context.Context, ids []core.MemoryID) ([]core.Memory, error)
}

// Builder creates and incrementally updates project summaries.
type Builder struct {
	source Source
}

func NewBuilder(source Source) (*Builder, error) {
	if source == nil {
		return nil, errors.New("project summary source is required")
	}
	return &Builder{source: source}, nil
}

// Build produces a version-1 summary from the supplied Memory IDs. Ineligible
// memories (wrong scope, non-active, no content, or no source refs) are
// skipped so every emitted statement stays source-consistent.
func (b *Builder) Build(ctx context.Context, scope core.Scope, memoryIDs []core.MemoryID, now time.Time) (Summary, error) {
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}
	if err := validateProjectScope(scope); err != nil {
		return Summary{}, err
	}
	if now.IsZero() {
		return Summary{}, errors.New("project summary update time is required")
	}
	ids := sortedUniqueMemoryIDs(memoryIDs)
	memories, err := b.source.Memories(ctx, ids)
	if err != nil {
		return Summary{}, fmt.Errorf("load project memories: %w", err)
	}
	requested := make(map[core.MemoryID]struct{}, len(ids))
	for _, id := range ids {
		requested[id] = struct{}{}
	}
	statements := make([]Statement, 0, len(memories))
	seen := make(map[core.MemoryID]struct{}, len(memories))
	for _, memory := range memories {
		if _, ok := requested[memory.ID]; !ok {
			continue // never admit a memory the caller did not ask for
		}
		if _, ok := seen[memory.ID]; ok {
			continue
		}
		statement, err := statementFromMemory(scope, memory)
		if err != nil {
			continue
		}
		statements = append(statements, statement)
		seen[memory.ID] = struct{}{}
	}
	return finalize(scope, statements, 1, now)
}

// Increment rebuilds only the changed Memory IDs and reuses every other
// statement from the previous summary. A changed ID that no longer resolves
// (deleted Memory) is removed. The result has version previous.Version+1 and
// is fingerprint-identical to a full Build over the union of old and new IDs.
func (b *Builder) Increment(ctx context.Context, previous Summary, changedIDs []core.MemoryID, now time.Time) (Summary, error) {
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}
	if err := previous.Validate(); err != nil {
		return Summary{}, fmt.Errorf("validate previous project summary: %w", err)
	}
	if now.IsZero() {
		return Summary{}, errors.New("project summary update time is required")
	}
	changed := make(map[core.MemoryID]struct{}, len(changedIDs))
	for _, id := range changedIDs {
		if id == "" {
			return Summary{}, errors.New("changed memory id must not be blank")
		}
		changed[id] = struct{}{}
	}
	statements := make([]Statement, 0, len(previous.Statements)+len(changed))
	seen := make(map[core.MemoryID]struct{}, len(previous.Statements)+len(changed))
	for _, statement := range previous.Statements {
		if _, ok := changed[statement.MemoryID]; ok {
			continue
		}
		statements = append(statements, statement)
		seen[statement.MemoryID] = struct{}{}
	}
	if len(changed) > 0 {
		ids := make([]core.MemoryID, 0, len(changed))
		for id := range changed {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		memories, err := b.source.Memories(ctx, ids)
		if err != nil {
			return Summary{}, fmt.Errorf("load changed project memories: %w", err)
		}
		for _, memory := range memories {
			if _, ok := changed[memory.ID]; !ok {
				continue
			}
			if _, ok := seen[memory.ID]; ok {
				continue
			}
			statement, err := statementFromMemory(previous.Scope, memory)
			if err != nil {
				continue
			}
			statements = append(statements, statement)
			seen[memory.ID] = struct{}{}
		}
	}
	return finalize(previous.Scope, statements, previous.Version+1, now)
}

// Verify re-reads every contributing Memory and asserts that each statement is
// still a faithful, source-consistent projection of canonical state. It is the
// audit counterpart of Build/Increment and never mutates the summary.
func (b *Builder) Verify(ctx context.Context, s Summary) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.Validate(); err != nil {
		return fmt.Errorf("validate project summary: %w", err)
	}
	if len(s.Statements) == 0 {
		return nil
	}
	memories, err := b.source.Memories(ctx, s.MemoryIDs())
	if err != nil {
		return fmt.Errorf("verify project memories: %w", err)
	}
	byID := make(map[core.MemoryID]core.Memory, len(memories))
	for _, memory := range memories {
		byID[memory.ID] = memory
	}
	for _, statement := range s.Statements {
		memory, ok := byID[statement.MemoryID]
		if !ok {
			return fmt.Errorf("source memory %q for statement %q is missing", statement.MemoryID, statement.ID)
		}
		expected, err := statementFromMemory(s.Scope, memory)
		if err != nil {
			return fmt.Errorf("statement %q no longer has valid source state: %w", statement.ID, err)
		}
		if expected.ID != statement.ID || expected.Text != statement.Text || !equalStringSlices(expected.SourceRefs, statement.SourceRefs) {
			return fmt.Errorf("statement %q is not source-consistent", statement.ID)
		}
	}
	return nil
}

func validateProjectScope(scope core.Scope) error {
	if err := scope.Validate(); err != nil {
		return fmt.Errorf("invalid project summary scope: %w", err)
	}
	if scope.Type != core.ScopeProject {
		return errors.New("project summary requires a project scope")
	}
	return nil
}

func statementFromMemory(scope core.Scope, memory core.Memory) (Statement, error) {
	if memory.Status != core.MemoryActive {
		return Statement{}, fmt.Errorf("memory %q is not active", memory.ID)
	}
	if memory.Scope != scope {
		return Statement{}, fmt.Errorf("memory %q is outside the project scope", memory.ID)
	}
	if strings.TrimSpace(memory.Content) == "" {
		return Statement{}, fmt.Errorf("memory %q has no content", memory.ID)
	}
	refs := memory.CanonicalSourceRefs()
	if len(refs) == 0 {
		return Statement{}, fmt.Errorf("memory %q has no source refs", memory.ID)
	}
	text := projectStatementText(memory.Content)
	if text == "" {
		return Statement{}, fmt.Errorf("memory %q has no usable statement text", memory.ID)
	}
	id, err := statementID(scope, memory.ID, text, refs)
	if err != nil {
		return Statement{}, err
	}
	return Statement{ID: id, Text: text, MemoryID: memory.ID, SourceRefs: refs}, nil
}

// projectStatementText normalises whitespace and truncates by runes so a raw
// transcript can never be smuggled into the summary verbatim.
func projectStatementText(content string) string {
	fields := strings.Fields(content)
	text := strings.Join(fields, " ")
	if utf8.RuneCountInString(text) <= MaxStatementChars {
		return text
	}
	runes := []rune(text)
	return strings.TrimSpace(string(runes[:MaxStatementChars]))
}

func statementID(scope core.Scope, memoryID core.MemoryID, text string, refs []string) (string, error) {
	payload := struct {
		Scope    core.Scope
		MemoryID core.MemoryID
		Text     string
		Refs     []string
	}{Scope: scope, MemoryID: memoryID, Text: text, Refs: sortedUniqueStrings(refs)}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode statement id: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return "stmt-" + hex.EncodeToString(sum[:16]), nil
}

func stableSummaryID(scope core.Scope) string {
	sum := sha256.Sum256([]byte(string(scope.Type) + "\x00" + scope.ID))
	return "project-summary-" + hex.EncodeToString(sum[:16])
}

func finalize(scope core.Scope, statements []Statement, version int64, now time.Time) (Summary, error) {
	sort.Slice(statements, func(i, j int) bool { return statements[i].ID < statements[j].ID })
	union := make([]string, 0, len(statements))
	for _, statement := range statements {
		union = append(union, statement.SourceRefs...)
	}
	result := Summary{
		ID:         stableSummaryID(scope),
		Scope:      scope,
		Version:    version,
		Statements: statements,
		SourceRefs: sortedUniqueStrings(union),
		UpdatedAt:  now.UTC(),
	}
	fingerprint, err := result.ComputeFingerprint()
	if err != nil {
		return Summary{}, err
	}
	result.Fingerprint = fingerprint
	if err := result.Validate(); err != nil {
		return Summary{}, fmt.Errorf("validate built project summary: %w", err)
	}
	return result, nil
}

func sortedUniqueMemoryIDs(ids []core.MemoryID) []core.MemoryID {
	out := append([]core.MemoryID(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return dedupeMemoryIDs(out)
}
