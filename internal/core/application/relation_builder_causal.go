package application

import (
	"strings"
	"time"

	"hippora/internal/core/domain"
)

// causalKeywords are the cheap candidate-discovery cues (Mnemon-style).
var causalKeywords = []string{
	"because", "therefore", "due to", "caused by", "as a result", "so that", "hence", "thus", "leads to", "led to",
	"因为", "所以", "因此", "导致", "由于", "致使", "以至于", "于是",
}

// hasCausalKeyword reports whether the text contains a causal cue.
func hasCausalKeyword(text string) bool {
	t := strings.ToLower(text)
	for _, k := range causalKeywords {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}

// tokenOverlap computes the Jaccard-like token overlap ratio used by Mnemon
// causal candidate discovery. It is the share of the smaller token set that
// also occurs in the other set.
func tokenOverlap(a, b string) float64 {
	ta, tb := causalTokens(a), causalTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	small, large := ta, tb
	if len(large) < len(small) {
		small, large = large, small
	}
	hit := 0
	for t := range small {
		if large[t] {
			hit++
		}
	}
	return float64(hit) / float64(len(small))
}

func causalTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == ' ' || r == '\n' || r == '\t' || r == ',' || r == '.' || r == ';' || r == ':' || r == '!' || r == '?' || r == '，' || r == '。' || r == '、'
	}) {
		if len([]rune(w)) >= 2 {
			out[w] = true
		}
	}
	return out
}

// sourceOccurredAt reads metadata.source_occurred_at (source event time).
func sourceOccurredAt(m domain.Memory) time.Time {
	if m.Metadata == nil {
		return time.Time{}
	}
	v := strings.TrimSpace(m.Metadata["source_occurred_at"])
	if v == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// sourceSessionID reads metadata.source_session_id.
func sourceSessionID(m domain.Memory) string {
	if m.Metadata == nil {
		return ""
	}
	return strings.TrimSpace(m.Metadata["source_session_id"])
}
