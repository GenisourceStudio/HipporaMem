package app

import (
	"context"
	"testing"

	"hippora/internal/domain"
)

// multiCompareModel returns "unrelated" for the first comparison and a target
// kind for subsequent ones, simulating a candidate that relates to a memory
// that is NOT the most recently updated.
type multiCompareModel struct {
	kind      domain.ResolutionKind
	callCount int
}

func (m *multiCompareModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, Usage, error) {
	return &domain.ExtractionResult{}, Usage{}, nil
}

func (m *multiCompareModel) Compare(ctx context.Context, c, e string) (domain.ResolutionKind, Usage, error) {
	m.callCount++
	if m.callCount == 1 {
		return domain.ResolutionUnrelated, Usage{}, nil
	}
	return m.kind, Usage{}, nil
}

func (m *multiCompareModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, Usage, error) {
	return nil, Usage{}, nil
}

func (m *multiCompareModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	return "", nil
}

func (m *multiCompareModel) Answer(ctx context.Context, question string, contexts []string) (string, Usage, error) {
	return "", Usage{}, nil
}

func (m *multiCompareModel) Judge(ctx context.Context, question, reference, predicted string) (bool, Usage, error) {
	return false, Usage{}, nil
}

func TestResolveComparesBeyondTopOne(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// Two active memories. "updated later" (the top-1 recall) is unrelated to
	// the candidate; "SQLite" (rank 2) is the one that gets superseded.
	seedMemory(t, store, domain.ID("m-later"), "a", "p", "semantic", "constraint", "记忆必须做作用域隔离")
	seedMemory(t, store, domain.ID("m-sqlite"), "a", "p", "semantic", "project_fact", "项目使用 SQLite 数据库")

	model := &multiCompareModel{kind: domain.ResolutionSupersede}
	resolver := NewResolver(store, model, nil)

	cand := &domain.Candidate{
		Content:         "项目改用 PostgreSQL 数据库",
		CognitiveType:   "semantic",
		ContentCategory: "project_fact",
		Confidence:      0.95,
		Importance:      0.9,
	}

	res, err := resolver.Resolve(ctx, cand, Scope{AgentID: "a", ProjectID: "p"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	// The first comparison returned unrelated, so Resolve must have compared a
	// second candidate and found supersede there.
	if res.Kind != domain.ResolutionSupersede {
		t.Fatalf("kind = %q, want supersede (must compare beyond top-1)", res.Kind)
	}
	if res.Existing == nil {
		t.Fatalf("existing should be non-nil for supersede")
	}
	if model.callCount < 2 {
		t.Errorf("expected at least 2 comparisons, got %d", model.callCount)
	}
}
