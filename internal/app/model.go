package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"hippora/internal/adapters/llm"
	"hippora/internal/domain"
)

// extractSystemPrompt instructs the model to produce structured memory
// candidates. The prompt and output schema are versioned and governed per
// docs 05 §15.
const extractSystemPrompt = `You extract durable, reusable memories from a piece of agent conversation.

Rules:
- Output ONLY a JSON object with a "candidates" array. No prose, no markdown fences.
- Ignore low-value filler, acknowledgments, and greetings.
- Each candidate must be a self-contained fact a future agent would find useful.
- "cognitive_type" is one of: semantic, episodic, procedural.
- "content_category" is one of: project_fact, user_preference, decision, constraint, lesson_learned, task_result.
- "confidence" and "importance" are floats in [0,1].
- Include a short "evidence.span" quoting the source text that supports the candidate.
- Prefer a few high-quality candidates over many weak ones; it is fine to return an empty array.

Schema:
{"candidates":[{"content":"...","cognitive_type":"semantic","content_category":"project_fact","confidence":0.95,"importance":0.8,"evidence":{"source_ref":"","span":"..."}}]}`

// llmModel adapts the Flowrig llm.Client to the app.Model port.
type llmModel struct {
	client *llm.Client
}

// NewModel wraps a Flowrig client as an app.Model.
func NewModel(client *llm.Client) Model {
	return &llmModel{client: client}
}

func (m *llmModel) Extract(ctx context.Context, text string) (*domain.ExtractionResult, Usage, error) {
	res, err := m.client.Complete(ctx, extractSystemPrompt,
		[]llm.Message{{Role: "user", Content: text}},
		2048,
	)
	if err != nil {
		return nil, Usage{}, err
	}

	usage := Usage{
		InputTokens:  res.InputTokens,
		OutputTokens: res.OutputTokens,
		Model:        res.Model,
	}

	cleaned := stripFences(res.Text)
	var out domain.ExtractionResult
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return nil, usage, fmt.Errorf("parse extraction JSON: %w (raw=%q)", err, truncate(res.Text, 300))
	}
	return &out, usage, nil
}

// compareSystemPrompt instructs the model to classify the relationship between
// a candidate memory and an existing memory.
const compareSystemPrompt = `You compare a candidate memory with an existing memory and classify their relationship.

Output ONLY a JSON object with a single field "relation". No prose, no fences.

"relation" must be exactly one of:
- "duplicate": the two mean the same thing.
- "reinforcement": the candidate is independent new evidence supporting the existing memory.
- "refine": the candidate adds a detail or qualifier to the existing memory.
- "supersede": the candidate replaces/updates the existing memory (a newer or corrected fact).
- "conflict": the candidate directly contradicts the existing memory.
- "unrelated": they concern different facts.

Example: {"relation":"duplicate"}`

// compareResult is the parsed Compare output.
type compareResult struct {
	Relation domain.ResolutionKind `json:"relation"`
}

func (m *llmModel) Compare(ctx context.Context, candidate, existing string) (domain.ResolutionKind, Usage, error) {
	prompt := fmt.Sprintf("Candidate:\n%s\n\nExisting:\n%s", candidate, existing)
	res, err := m.client.Complete(ctx, compareSystemPrompt,
		[]llm.Message{{Role: "user", Content: prompt}},
		256,
	)
	if err != nil {
		return "", Usage{}, err
	}
	usage := Usage{
		InputTokens:  res.InputTokens,
		OutputTokens: res.OutputTokens,
		Model:        res.Model,
	}

	cleaned := stripFences(res.Text)
	var out compareResult
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return "", usage, fmt.Errorf("parse compare JSON: %w (raw=%q)", err, truncate(res.Text, 200))
	}
	if out.Relation == "" {
		return "", usage, fmt.Errorf("empty relation in compare result")
	}
	return out.Relation, usage, nil
}

// extractEntitiesSystemPrompt instructs the model to extract named entities.
const extractEntitiesSystemPrompt = `Extract named entities from a memory. A named entity is a specific person, project, product, tool, technology, or organization mentioned in the text.

Output ONLY a JSON object with an "entities" array. No prose, no fences.

Each entity has:
- "name": the canonical name (e.g. "SQLite", "Hippora", "PostgreSQL").
- "type": one of "technology", "project", "product", "tool", "person", "organization".

Example: {"entities":[{"name":"SQLite","type":"technology"},{"name":"Hippora","type":"project"}]}`

// entitiesResult is the parsed ExtractEntities output.
type entitiesResult struct {
	Entities []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"entities"`
}

func (m *llmModel) ExtractEntities(ctx context.Context, content string) ([]domain.Entity, Usage, error) {
	res, err := m.client.Complete(ctx, extractEntitiesSystemPrompt,
		[]llm.Message{{Role: "user", Content: content}},
		512,
	)
	if err != nil {
		return nil, Usage{}, err
	}
	usage := Usage{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens, Model: res.Model}

	cleaned := stripFences(res.Text)
	var out entitiesResult
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return nil, usage, fmt.Errorf("parse entities JSON: %w (raw=%q)", err, truncate(res.Text, 300))
	}

	entities := make([]domain.Entity, 0, len(out.Entities))
	for _, e := range out.Entities {
		entities = append(entities, domain.Entity{
			CanonicalName:  e.Name,
			NormalizedName: strings.ToLower(strings.TrimSpace(e.Name)),
			EntityType:     e.Type,
		})
	}
	return entities, usage, nil
}

// stripFences removes markdown code fences and any leading/trailing prose the
// model may have added around the JSON.
func stripFences(s string) string {
	s = strings.TrimSpace(s)
	// Remove ```json ... ``` fences.
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
	}
	// Fallback: extract the first {...} block.
	if !strings.HasPrefix(s, "{") {
		start := strings.Index(s, "{")
		end := strings.LastIndex(s, "}")
		if start >= 0 && end > start {
			s = s[start : end+1]
		}
	}
	return strings.TrimSpace(s)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
