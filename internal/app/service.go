// Package app contains the Application Services: business use-case
// orchestration that sits between the integration layer (HTTP/MCP) and the
// Cognitive Core. Complex semantic rules belong to the domain, not here
// (docs 10 §6).
package app

import (
	"context"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// Model is the narrow model port the application depends on. The concrete
// Flowrig client (internal/adapters/llm) implements it; the app never imports
// the adapter directly (docs 05 §14, docs 10 §8).
type Model interface {
	// Extract asks the model to turn a piece of text into structured memory
	// candidates. It returns the parsed candidates plus token usage for
	// observability.
	Extract(ctx context.Context, text string) (*domain.ExtractionResult, Usage, error)

	// Compare classifies the relationship between a candidate and an existing
	// memory (docs 05 §8, docs 08 §8): duplicate / reinforcement / refines /
	// supersedes / contradicts / unrelated.
	Compare(ctx context.Context, candidate, existing string) (domain.ResolutionKind, Usage, error)

	// ExtractEntities extracts named entities (people, projects, tools, tech)
	// from a memory's content (docs 05 §4).
	ExtractEntities(ctx context.Context, content string) ([]domain.Entity, Usage, error)

	// Answer generates an answer to a question from retrieved context chunks
	// (LoCoMo QA task, docs 18 §5.3).
	Answer(ctx context.Context, question string, contexts []string) (string, Usage, error)

	// Judge scores a predicted answer against a reference (ground-truth) answer
	// as an LLM-as-a-Judge (LoCoMo QA task, docs 18 §5.4).
	Judge(ctx context.Context, question, reference, predicted string) (bool, Usage, error)

	// CompleteSummary distils a batch of dialogue turns into dense facts.
	// Used by SummaryService (docs 18 §10).
	CompleteSummary(ctx context.Context, system, prompt string) (string, error)
}

// CompletenessChecker is an OPTIONAL capability of a Model. It decides whether
// retrieved context is sufficient to answer a question, and when it is not,
// proposes a follow-up retrieval query. It is intentionally a separate narrow
// interface so models that do not support it keep satisfying app.Model and the
// single-round evaluation path remains unchanged (docs 19 §4).
type CompletenessChecker interface {
	CheckCompleteness(ctx context.Context, question string, contexts []string) (sufficient bool, followUpQuery string, err error)
}

// Usage reports token consumption for one model call.
type Usage struct {
	InputTokens  int
	OutputTokens int
	Model        string
}

// Store is the storage dependency injected into services.
type Store = storage.Store

// IngestInput is the normalized event submission (docs 13 §7.2).
type IngestInput struct {
	EventType      string
	Scope          Scope
	OccurredAt     string
	Source         SourceInput
	Content        ContentInput
	IdempotencyKey string
}

// Scope identifies the agent/project/workspace context (docs 13 §5).
type Scope struct {
	AgentID     string `json:"agent_id"`
	ProjectID   string `json:"project_id"`
	WorkspaceID string `json:"workspace_id"`
}

// SourceInput describes where the event came from.
type SourceInput struct {
	SourceType string `json:"source_type"`
	SourceRef  string `json:"source_ref"`
}

// ContentInput is the event payload.
type ContentInput struct {
	Text string `json:"text"`
}

// IngestResult is the outcome of accepting an event for processing.
type IngestResult struct {
	EventID          string
	Status           string
	ProcessingStatus string
}
