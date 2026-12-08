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

// answerSystemPrompt instructs the model to answer a question using only the
// provided context, for the LoCoMo QA task (docs 18 §5.3).
const answerSystemPrompt = `You answer a question about a conversation using ONLY the retrieved context provided below. Do not use outside knowledge beyond what the context supports. Answer concisely and directly. If the context is insufficient, say so.`

func (m *llmModel) Answer(ctx context.Context, question string, contexts []string) (string, Usage, error) {
	var sb strings.Builder
	sb.WriteString("Context:\n")
	for i, c := range contexts {
		fmt.Fprintf(&sb, "[%d] %s\n", i+1, c)
	}
	sb.WriteString("\nQuestion: ")
	sb.WriteString(question)

	// The gateway's auto/hy4flash-free model ignores the "thinking: disabled"
	// hint and its reasoning length is unpredictable (measured 177 to >4096
	// tokens for comparable questions). 4096 was not enough and produced
	// sporadic "empty reply" 502s, so the budget is deliberately oversized:
	// the cost is only paid when the model actually reasons that long
	// (docs 18 §10.8).
	res, err := m.client.CompleteNoThinking(ctx, answerSystemPrompt,
		[]llm.Message{{Role: "user", Content: sb.String()}},
		16384,
	)
	if err != nil {
		return "", Usage{}, err
	}
	usage := Usage{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens, Model: res.Model}
	return strings.TrimSpace(res.Text), usage, nil
}

// judgeSystemPrompt instructs the model to judge whether a predicted answer is
// correct given a reference answer (LLM-as-a-Judge, LoCoMo QA task, docs 18
// §5.4). It outputs a strict JSON object.
const judgeSystemPrompt = `You judge whether a predicted answer to a question is correct, given a reference (ground-truth) answer.

Output ONLY a JSON object with a single boolean field "correct". No prose, no fences.

"correct" is true when the predicted answer conveys the same fact as the reference answer. Judge meaning, not wording:
- Minor phrasing, synonym, or formatting differences are fine (e.g. "7 May 2023" vs "May 7, 2023").
- A relative time expression that resolves to the reference date is correct when the question supplies the anchor date (e.g. reference "2022" vs predicted "last year" for a conversation dated 2022 is correct).
- If the predicted answer is vaguer than the reference but still points to the same fact, count it correct (e.g. reference "March" vs predicted "in spring" is NOT enough, but reference "2022" vs predicted "two years ago" with a 2024 anchor is correct).

"correct" is false when the predicted answer is wrong, misses the key fact, contradicts the reference, or says it does not know.

Example: {"correct":true}`

// judgeResult is the parsed Judge output.
type judgeResult struct {
	Correct bool `json:"correct"`
}

func (m *llmModel) Judge(ctx context.Context, question, reference, predicted string) (bool, Usage, error) {
	prompt := fmt.Sprintf("Question:\n%s\n\nReference answer:\n%s\n\nPredicted answer:\n%s", question, reference, predicted)
	// Same oversized budget as Answer for the same reason (unpredictable
	// reasoning length). Temperature stays unset: this model loops
	// indefinitely at temperature=0. Determinism comes from the strict JSON
	// contract in the system prompt (docs 18 §10.8).
	res, err := m.client.CompleteNoThinking(ctx, judgeSystemPrompt,
		[]llm.Message{{Role: "user", Content: prompt}},
		8192,
	)
	if err != nil {
		return false, Usage{}, err
	}
	usage := Usage{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens, Model: res.Model}

	cleaned := stripFences(res.Text)
	var out judgeResult
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return false, usage, fmt.Errorf("parse judge JSON: %w (raw=%q)", err, truncate(res.Text, 200))
	}
	return out.Correct, usage, nil
}

// completenessSystemPrompt asks whether the retrieved context is enough to
// answer, and for a focused follow-up query when it is not (docs 19 §4).
const completenessSystemPrompt = `You decide whether the retrieved context is sufficient to answer the question.

Output ONLY a JSON object with two fields:
- "sufficient": true or false
- "follow_up": a short search query that would find the MISSING evidence, or an empty string when sufficient is true.

Rules:
- sufficient=true only when the context contains the concrete facts needed for a complete answer.
- If the question asks for a LIST (items, books, places, activities) and the context mentions only one or two, it is NOT sufficient; ask for more instances of that category.
- The follow-up query must be about the TOPIC, not the person's name: a name appears in most turns and is useless as a search term.
- Do not ask for the answer itself. Ask for the missing evidence.

Example: {"sufficient":false,"follow_up":"collectibles collection jerseys"}`

type completenessResult struct {
	Sufficient bool   `json:"sufficient"`
	FollowUp   string `json:"follow_up"`
}

// CheckCompleteness implements CompletenessChecker. It is deliberately simple:
// one short model call, strict JSON output, no reasoning (docs 19 §4).
func (m *llmModel) CheckCompleteness(ctx context.Context, question string, contexts []string) (bool, string, error) {
	var sb strings.Builder
	sb.WriteString("Question:\n")
	sb.WriteString(question)
	sb.WriteString("\n\nRetrieved context:\n")
	for i, c := range contexts {
		fmt.Fprintf(&sb, "[%d] %s\n", i+1, c)
	}

	res, err := m.client.CompleteNoThinking(ctx, completenessSystemPrompt,
		[]llm.Message{{Role: "user", Content: sb.String()}},
		256,
	)
	if err != nil {
		return false, "", err
	}

	cleaned := stripFences(res.Text)
	var out completenessResult
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return false, "", fmt.Errorf("parse completeness JSON: %w (raw=%q)", err, truncate(res.Text, 200))
	}
	return out.Sufficient, strings.TrimSpace(out.FollowUp), nil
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

// CompleteSummary distils a batch of dialogue turns into dense facts. It uses
// the same strict no-thinking completion path as Answer/Judge so JSON output is
// reliable (docs 18 §10).
func (m *llmModel) CompleteSummary(ctx context.Context, system, prompt string) (string, error) {
	res, err := m.client.CompleteNoThinking(ctx, system,
		[]llm.Message{{Role: "user", Content: prompt}},
		16384,
	)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}
