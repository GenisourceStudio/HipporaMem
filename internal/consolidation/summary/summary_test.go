package summary

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	core "hippora/internal/core/domain"
)

type memorySource struct {
	memories map[core.MemoryID]core.Memory
	requests [][]core.MemoryID
}

func newMemorySource(memories ...core.Memory) *memorySource {
	source := &memorySource{memories: map[core.MemoryID]core.Memory{}}
	for _, memory := range memories {
		source.memories[memory.ID] = memory
	}
	return source
}

func (s *memorySource) Memories(_ context.Context, ids []core.MemoryID) ([]core.Memory, error) {
	s.requests = append(s.requests, append([]core.MemoryID(nil), ids...))
	out := make([]core.Memory, 0, len(ids))
	for _, id := range ids {
		if memory, ok := s.memories[id]; ok {
			out = append(out, memory)
		}
	}
	return out, nil
}

func (s *memorySource) put(memory core.Memory) { s.memories[memory.ID] = memory }

func (s *memorySource) remove(id core.MemoryID) { delete(s.memories, id) }

func (s *memorySource) lastRequest() []core.MemoryID {
	if len(s.requests) == 0 {
		return nil
	}
	return s.requests[len(s.requests)-1]
}

func projectMemory(id, content string, refs ...string) core.Memory {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	return core.Memory{
		ID:         core.MemoryID(id),
		Type:       "project_fact",
		Content:    content,
		Scope:      core.Scope{Type: core.ScopeProject, ID: "hippora"},
		Importance: 0.7,
		Confidence: 0.9,
		Status:     core.MemoryActive,
		SourceRefs: refs,
		CreatedAt:  now.Add(-time.Hour),
		UpdatedAt:  now,
	}
}

func mustBuilder(t *testing.T, source *memorySource) *Builder {
	t.Helper()
	builder, err := NewBuilder(source)
	if err != nil {
		t.Fatal(err)
	}
	return builder
}

func joinMemoryIDs(ids []core.MemoryID) string {
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, string(id))
	}
	return strings.Join(values, ",")
}

func TestBuildProducesSourceConsistentSummary(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	source := newMemorySource(
		projectMemory("m1", "HipporaMem uses SQLite WAL", "session-1/dia-3"),
		projectMemory("m2", "Memory writes commit relations and idempotency in one transaction", "session-2/dia-7", "session-3/dia-1"),
	)
	builder := mustBuilder(t, source)

	built, err := builder.Build(ctx, core.Scope{Type: core.ScopeProject, ID: "hippora"}, []core.MemoryID{"m2", "m1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if built.Version != 1 || len(built.Statements) != 2 {
		t.Fatalf("unexpected summary: %+v", built)
	}
	if err := builder.Verify(ctx, built); err != nil {
		t.Fatalf("built summary is not source-consistent: %v", err)
	}
	union := []string{}
	for _, statement := range built.Statements {
		union = append(union, statement.SourceRefs...)
		if utf8.RuneCountInString(statement.Text) > MaxStatementChars {
			t.Fatalf("statement %q too long", statement.ID)
		}
	}
	if len(built.SourceRefs) != 3 || built.SourceRefs[0] != "session-1/dia-3" {
		t.Fatalf("unexpected source ref union: %v", built.SourceRefs)
	}
	if got := joinMemoryIDs(built.MemoryIDs()); got != "m1,m2" {
		t.Fatalf("memory IDs = %q", got)
	}

	again, err := builder.Build(ctx, core.Scope{Type: core.ScopeProject, ID: "hippora"}, []core.MemoryID{"m1", "m2"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if again.Fingerprint != built.Fingerprint {
		t.Fatal("summary fingerprint is not deterministic")
	}
}

func TestBuildSkipsIneligibleMemories(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	foreign := projectMemory("foreign", "Not in this project", "s1")
	foreign.Scope = core.Scope{Type: core.ScopeProject, ID: "other"}
	archived := projectMemory("archived", "Archived fact", "s2")
	archived.Status = core.MemoryArchived
	noSource := projectMemory("no-source", "Fact without a source", "")
	noSource.SourceRef = ""
	noSource.SourceRefs = nil
	valid := projectMemory("valid", "Current project fact", "s3")
	source := newMemorySource(foreign, archived, noSource, valid)
	builder := mustBuilder(t, source)

	built, err := builder.Build(ctx, core.Scope{Type: core.ScopeProject, ID: "hippora"}, []core.MemoryID{"foreign", "archived", "no-source", "valid"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Statements) != 1 || built.Statements[0].MemoryID != "valid" {
		t.Fatalf("ineligible memory was admitted: %+v", built.Statements)
	}
	if err := builder.Verify(ctx, built); err != nil {
		t.Fatal(err)
	}
}

func TestIncrementMatchesFullBuildAndIsIncremental(t *testing.T) {
	ctx := context.Background()
	now1 := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	now2 := now1.Add(time.Hour)
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	source := newMemorySource(
		projectMemory("m1", "Original first fact", "s1"),
		projectMemory("m2", "Original second fact", "s2"),
	)
	builder := mustBuilder(t, source)
	initial, err := builder.Build(ctx, scope, []core.MemoryID{"m1", "m2"}, now1)
	if err != nil {
		t.Fatal(err)
	}

	// m1 is deleted, m2 is revised, m3 is added.
	source.remove("m1")
	source.put(projectMemory("m2", "Revised second fact with more detail", "s2", "s4"))
	source.put(projectMemory("m3", "New third fact", "s5"))
	requestsBefore := len(source.requests)

	incremental, err := builder.Increment(ctx, initial, []core.MemoryID{"m1", "m2", "m3"}, now2)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.requests) != requestsBefore+1 {
		t.Fatalf("Increment made %d source lookups, want exactly one", len(source.requests)-requestsBefore)
	}
	if got := joinMemoryIDs(source.lastRequest()); got != "m1,m2,m3" {
		t.Fatalf("Increment looked up %q, want only changed IDs", got)
	}
	if incremental.Version != 2 || initial.Version != 1 {
		t.Fatalf("versions = %d -> %d", initial.Version, incremental.Version)
	}

	full, err := builder.Build(ctx, scope, []core.MemoryID{"m1", "m2", "m3"}, now2)
	if err != nil {
		t.Fatal(err)
	}
	if incremental.Fingerprint != full.Fingerprint {
		t.Fatalf("incremental fingerprint %q != full build %q", incremental.Fingerprint, full.Fingerprint)
	}
	if err := builder.Verify(ctx, incremental); err != nil {
		t.Fatalf("incremental summary is not source-consistent: %v", err)
	}

	diff := DiffSummaries(initial, incremental)
	if len(diff.Removed) != 1 || diff.Removed[0] != "m1" {
		t.Fatalf("removed = %v", diff.Removed)
	}
	if len(diff.Changed) != 1 || diff.Changed[0] != "m2" {
		t.Fatalf("changed = %v", diff.Changed)
	}
	if len(diff.Added) != 1 || diff.Added[0] != "m3" {
		t.Fatalf("added = %v", diff.Added)
	}
}

func TestVerifyDetectsSourceDrift(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	source := newMemorySource(projectMemory("m1", "A stable fact", "s1"))
	builder := mustBuilder(t, source)
	built, err := builder.Build(ctx, scope, []core.MemoryID{"m1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := builder.Verify(ctx, built); err != nil {
		t.Fatal(err)
	}

	drifted := projectMemory("m1", "A fact whose source changed", "s99")
	source.put(drifted)
	if err := builder.Verify(ctx, built); err == nil {
		t.Fatal("Verify accepted a summary whose source memory drifted")
	}
}

func TestStatementTextIsBoundedAndNormalised(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	longContent := strings.Repeat("speaker: raw transcript turn\twith tabs\n", 40)
	source := newMemorySource(projectMemory("raw", longContent, "s1"))
	builder := mustBuilder(t, source)
	built, err := builder.Build(ctx, scope, []core.MemoryID{"raw"}, now)
	if err != nil {
		t.Fatal(err)
	}
	text := built.Statements[0].Text
	if utf8.RuneCountInString(text) > MaxStatementChars {
		t.Fatalf("raw transcript leaked: %d chars", utf8.RuneCountInString(text))
	}
	if text == longContent {
		t.Fatal("statement is a verbatim raw transcript copy")
	}
	if strings.Contains(text, "\n") || strings.Contains(text, "\t") {
		t.Fatalf("statement retained raw transcript whitespace: %q", text)
	}
	if err := builder.Verify(ctx, built); err != nil {
		t.Fatal(err)
	}
}

func TestSummaryValidateRejectsTampering(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	source := newMemorySource(projectMemory("m1", "A fact", "s1"))
	builder := mustBuilder(t, source)
	built, err := builder.Build(ctx, scope, []core.MemoryID{"m1"}, now)
	if err != nil {
		t.Fatal(err)
	}

	tampered := built
	tampered.Statements = append([]Statement(nil), built.Statements...)
	tampered.Statements[0].Text = "A different fact"
	if err := tampered.Validate(); err == nil {
		t.Fatal("Validate accepted tampered statement text")
	}
	missingRefs := built
	missingRefs.SourceRefs = nil
	if err := missingRefs.Validate(); err == nil {
		t.Fatal("Validate accepted a summary without source refs")
	}
}

func TestBuildRejectsNonProjectScopeAndMissingSource(t *testing.T) {
	ctx := context.Background()
	if _, err := NewBuilder(nil); err == nil {
		t.Fatal("NewBuilder accepted a nil source")
	}
	builder := mustBuilder(t, newMemorySource())
	if _, err := builder.Build(ctx, core.Scope{Type: core.ScopePersonal}, []core.MemoryID{"m1"}, time.Now()); err == nil {
		t.Fatal("Build accepted a non-project scope")
	}
	if _, err := builder.Build(ctx, core.Scope{Type: core.ScopeProject, ID: "hippora"}, nil, time.Time{}); err == nil {
		t.Fatal("Build accepted a zero timestamp")
	}
}

func TestIncrementRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	scope := core.Scope{Type: core.ScopeProject, ID: "hippora"}
	source := newMemorySource(projectMemory("m1", "A fact", "s1"))
	builder := mustBuilder(t, source)
	built, err := builder.Build(ctx, scope, []core.MemoryID{"m1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	invalidPrevious := built
	invalidPrevious.Fingerprint = "bad"
	if _, err := builder.Increment(ctx, invalidPrevious, []core.MemoryID{"m1"}, now); err == nil {
		t.Fatal("Increment accepted an invalid previous summary")
	}
	if _, err := builder.Increment(ctx, built, []core.MemoryID{""}, now); err == nil {
		t.Fatal("Increment accepted a blank changed memory ID")
	}
}
