package domain

// Candidate is a structured memory candidate produced by the extraction stage
// before deduplication and persistence (docs 05 §4, §6).
type Candidate struct {
	Content         string          `json:"content"`
	CognitiveType   CognitiveType   `json:"cognitive_type"`
	ContentCategory ContentCategory `json:"content_category"`
	Confidence      float64         `json:"confidence"`
	Importance      float64         `json:"importance"`
	ValidFrom       *string         `json:"valid_from,omitempty"`
	ValidUntil      *string         `json:"valid_until,omitempty"`
	Evidence        Evidence        `json:"evidence"`
}

// Evidence points at the source span that supports a candidate (docs 05 §4).
type Evidence struct {
	SourceRef string `json:"source_ref"`
	Span      string `json:"span"`
}

// ExtractionResult is the validated output of the LLM extraction stage. A
// single event may yield zero or more candidates.
type ExtractionResult struct {
	Candidates []Candidate `json:"candidates"`
}

// ResolutionKind is the outcome of comparing a candidate against existing
// memories (docs 05 §8).
type ResolutionKind string

const (
	ResolutionNew           ResolutionKind = "new"
	ResolutionDuplicate     ResolutionKind = "duplicate"
	ResolutionReinforcement ResolutionKind = "reinforcement"
	ResolutionRefine        ResolutionKind = "refine"
	ResolutionSupersede     ResolutionKind = "supersede"
	ResolutionConflict      ResolutionKind = "conflict"
	ResolutionUnrelated     ResolutionKind = "unrelated"
	ResolutionPendingReview ResolutionKind = "pending_review"
)
