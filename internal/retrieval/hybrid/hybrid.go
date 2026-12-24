// Package hybrid implements the RET-005 admission strategy: a deterministic
// weighted fusion of multiple embedding-model cosine scores plus a small
// character-bigram lexical overlap bonus. It is provider-neutral: callers
// supply one score per model per candidate; this package never calls an LLM
// or reads raw session data.
package hybrid

import (
	"errors"
	"math"
	"sort"
	"strings"
	"unicode"
)

// Candidate is one retrieval candidate with its canonical Memory ID and text.
type Candidate struct {
	ID      string
	Content string
}

// Config controls the fusion. Weights are keyed by model name; alpha is the
// lexical bonus coefficient. Defaults are the measured RET-005 configuration:
// bge-m3 0.7 + qwen3 0.3 and alpha 0.1.
type Config struct {
	Weights map[string]float64
	Alpha   float64
}

func DefaultConfig() Config {
	return Config{Weights: map[string]float64{"bge-m3": 0.7, "qwen3-embedding": 0.3}, Alpha: 0.1}
}

func (c Config) Validate() error {
	if len(c.Weights) == 0 {
		return errors.New("at least one model weight is required")
	}
	sum := 0.0
	for name, w := range c.Weights {
		if strings.TrimSpace(name) == "" {
			return errors.New("model name is required")
		}
		if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 {
			return errors.New("model weight must be finite and non-negative")
		}
		sum += w
	}
	if math.Abs(sum-1.0) > 1e-6 {
		return errors.New("model weights must sum to 1")
	}
	if c.Alpha < 0 || c.Alpha > 0.5 || math.IsNaN(c.Alpha) {
		return errors.New("alpha must be within [0,0.5]")
	}
	return nil
}

// BigramOverlap returns the fraction of query character bigrams present in
// content. Whitespace is ignored; Latin text is lowercased. It is a bounded
// lexical signal in [0,1] and never returns raw content.
func BigramOverlap(query, content string) float64 {
	q := bigrams(query)
	if len(q) == 0 {
		return 0
	}
	c := bigrams(content)
	hits := 0
	for g := range q {
		if c[g] {
			hits++
		}
	}
	return float64(hits) / float64(len(q))
}

func bigrams(s string) map[string]bool {
	out := map[string]bool{}
	runes := []rune(strings.ToLower(s))
	for i := 0; i+1 < len(runes); i++ {
		a, b := runes[i], runes[i+1]
		if unicode.IsSpace(a) || unicode.IsSpace(b) {
			continue
		}
		out[string([]rune{a, b})] = true
	}
	return out
}

// Score combines per-model cosine scores and the lexical bonus into one rank
// score. Missing model scores are treated as 0 (the candidate was not scored).
func Score(query, content string, scores map[string]float64, cfg Config) float64 {
	total := 0.0
	for name, w := range cfg.Weights {
		if s, ok := scores[name]; ok {
			if !math.IsNaN(s) && !math.IsInf(s, 0) {
				total += w * s
			}
		}
	}
	return total + cfg.Alpha*BigramOverlap(query, content)
}

// Rank returns the top candidate IDs ordered by score descending, then ID
// ascending for deterministic ties. scoresByModel is keyed by model then
// candidate ID.
func Rank(query string, candidates []Candidate, scoresByModel map[string]map[string]float64, cfg Config, limit int) ([]string, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if limit < 0 {
		return nil, errors.New("limit must be non-negative")
	}
	type ranked struct {
		id    string
		score float64
	}
	rows := make([]ranked, 0, len(candidates))
	for _, c := range candidates {
		if c.ID == "" {
			return nil, errors.New("candidate id is required")
		}
		scores := map[string]float64{}
		for name, byID := range scoresByModel {
			if s, ok := byID[c.ID]; ok {
				scores[name] = s
			}
		}
		rows = append(rows, ranked{c.ID, Score(query, c.Content, scores, cfg)})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].score != rows[j].score {
			return rows[i].score > rows[j].score
		}
		return rows[i].id < rows[j].id
	})
	if limit == 0 || limit > len(rows) {
		limit = len(rows)
	}
	out := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, rows[i].id)
	}
	return out, nil
}
