package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hippora/internal/domain"
)

// summarySystemPrompt asks the model to distil dialogue into dense facts.
// Each fact is self-contained and carries its time anchor — unlike a raw turn,
// where the answer is buried among filler (docs 18 §10).
const summarySystemPrompt = `You distill a two-person conversation into a list of concise, self-contained facts worth remembering.

Output ONLY a JSON object: {"facts":[{"content":"...","dia_ids":["D1:3"]}, ...]}

Rules:
- Each fact is ONE sentence, explicit about who did what and when. Resolve relative times ("yesterday", "last week") using the session date shown.
- "dia_ids" lists the exact turn IDs that support the fact.
- No greetings, no filler, no unanswered questions.
- Include preferences, plans, achievements, relationships, locations, dates and notable events.
- Roughly one fact per 3-5 meaningful turns; an empty array is fine.`

type summaryFact struct {
	Content string   `json:"content"`
	DiaIDs  []string `json:"dia_ids"`
}

type summaryResult struct {
	Facts []summaryFact `json:"facts"`
}

// SummaryTurn is one dialogue turn fed to the summarizer.
type SummaryTurn struct {
	Speaker    string
	DiaID      string
	Text       string
	SessionDate string
}

// SummaryService distils raw dialogue turns into the summary index. It is part
// of Memory Formation, not evaluation — any caller (HTTP, MCP, eval) can use it.
type SummaryService struct {
	model   Model
	store   Store
	newID   IDGenerator
	batchSize int
}

// JobTypeSummary is the background job type for summary distillation.
const JobTypeSummary = "summary"

// SummaryJobInput is the payload of a summary job.
type SummaryJobInput struct {
	AgentID   string        `json:"agent_id"`
	ProjectID string        `json:"project_id"`
	Turns     []SummaryTurn `json:"turns"`
}

// Enqueue queues a background summary job. Unlike Generate (synchronous), this
// lets the Worker distil lazily and keeps the online ingest path fast.
func (s *SummaryService) Enqueue(ctx context.Context, agentID, projectID string, turns []SummaryTurn) error {
	job, err := s.newJob(agentID, projectID, turns)
	if err != nil {
		return err
	}
	if job == nil {
		return nil
	}
	if err := s.store.Jobs().Create(ctx, job); err != nil {
		return fmt.Errorf("enqueue summary job: %w", err)
	}
	return nil
}

// newJob builds a summary job without persisting it. SummaryTrigger uses this
// inside the same transaction that removes the pending batch.
func (s *SummaryService) newJob(agentID, projectID string, turns []SummaryTurn) (*domain.Job, error) {
	if len(turns) == 0 {
		return nil, nil
	}
	payload, err := json.Marshal(SummaryJobInput{AgentID: agentID, ProjectID: projectID, Turns: turns})
	if err != nil {
		return nil, fmt.Errorf("marshal summary job: %w", err)
	}
	now := time.Now().UTC()
	return &domain.Job{
		ID: s.newID(), JobType: JobTypeSummary, Status: domain.JobPending,
		Payload: map[string]any{"input": string(payload)}, MaxAttempts: 3,
		AvailableAt: now, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// NewSummaryService builds a SummaryService.
func NewSummaryService(model Model, store Store, newID IDGenerator) *SummaryService {
	return &SummaryService{model: model, store: store, newID: newID, batchSize: 15}
}

// SetBatchSize overrides the number of turns per LLM call (default 15).
func (s *SummaryService) SetBatchSize(n int) *SummaryService {
	if n > 0 { s.batchSize = n }
	return s
}

// Generate distils turns grouped by speaker into summaries and persists them.
// Returns the number of summaries created.
func (s *SummaryService) Generate(ctx context.Context, agentID, projectID string, turns []SummaryTurn) (int, error) {
	if len(turns) == 0 {
		return 0, nil
	}

	bySpeaker := map[string][]string{}
	for _, t := range turns {
		line := fmt.Sprintf("[%s | %s] %s: %s", t.SessionDate, t.DiaID, t.Speaker, t.Text)
		bySpeaker[t.Speaker] = append(bySpeaker[t.Speaker], line)
	}

	// Stable speaker order for deterministic IDs.
	speakers := make([]string, 0, len(bySpeaker))
	for sp := range bySpeaker { speakers = append(speakers, sp) }
	sortStrings(speakers)

	count := 0
	for _, speaker := range speakers {
		lines := bySpeaker[speaker]
		for start := 0; start < len(lines); start += s.batchSize {
			end := start + s.batchSize
			if end > len(lines) { end = len(lines) }

			txt, err := s.model.CompleteSummary(ctx, summarySystemPrompt, strings.Join(lines[start:end], "\n"))
			if err != nil {
				return count, fmt.Errorf("summarize %s: %w", speaker, err)
			}
			var parsed summaryResult
			cleaned := stripSummaryFences(txt)
			if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
				return count, fmt.Errorf("parse summary JSON: %w (raw=%q)", err, truncateSummary(cleaned, 200))
			}

			for _, f := range parsed.Facts {
				if strings.TrimSpace(f.Content) == "" { continue }
				now := time.Now().UTC()
				sum := &domain.Summary{
					ID:        s.newID(),
					AgentID:   agentIDForSpeaker(agentID, speaker),
					ProjectID: projectID,
					Content:   f.Content,
					DiaIDs:    f.DiaIDs,
					CreatedAt: now,
					UpdatedAt: now,
				}
				if err := s.store.Summaries().Create(ctx, sum); err != nil {
					return count, fmt.Errorf("store summary: %w", err)
				}
				count++
			}
		}
	}
	return count, nil
}

// agentIDForSpeaker keeps the LoCoMo convention of one agent per speaker.
// General callers pass an agentID that already encodes scope, so the speaker
// is only appended when it adds information.
func agentIDForSpeaker(agentID, speaker string) string {
	if speaker == "" || strings.HasSuffix(agentID, "/"+speaker) { return agentID }
	return agentID + "/" + speaker
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- { s[j], s[j-1] = s[j-1], s[j] }
	}
}

func stripSummaryFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 { s = s[i+1:] }
		if i := strings.LastIndex(s, "```"); i >= 0 { s = s[:i] }
	}
	if !strings.HasPrefix(s, "{") {
		start, end := strings.Index(s, "{"), strings.LastIndex(s, "}")
		if start >= 0 && end > start { s = s[start : end+1] }
	}
	return strings.TrimSpace(s)
}

func truncateSummary(s string, n int) string {
	if len(s) <= n { return s }
	return s[:n] + "..."
}
