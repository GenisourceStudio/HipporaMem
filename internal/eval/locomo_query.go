package eval

import (
	"sort"
	"strings"
)

// multiHopQueryVariants derives secondary retrieval queries for aggregation
// questions ("What items does John collect?", "Which locations has Tim been to?").
//
// A single semantic embedding of such a question lands on one or two of the
// answer's scattered mentions, because the mentions themselves do not resemble
// the question. Splitting the question into (subject, predicate) and querying
// each separately pulls in turns that share the subject or the predicate but
// not both, which is exactly how the gold evidence is distributed
// (docs 18 §10.9).
//
// The function is deliberately rule-based rather than model-driven: it costs no
// tokens, stays deterministic, and the evaluation can be replayed exactly.
// MultiHopQueryVariants exposes the rule-based (subject, predicate) variants
// for callers outside package eval (e.g. the Core LoCoMo adaptor).
func MultiHopQueryVariants(question string) []string { return multiHopQueryVariants(question) }

func multiHopQueryVariants(question string) []string {
	q := strings.TrimSpace(question)
	if q == "" {
		return nil
	}

	// Normalize trailing punctuation so the extracted chunks are clean.
	q = strings.TrimRight(q, "?？.")

	words := strings.Fields(q)
	if len(words) < 3 {
		return nil
	}

	subject, predicate := splitSubjectPredicate(q)

	var variants []string

	// The subject is deliberately NOT used as a variant. In a two-person
	// conversation the name appears in a majority of turns (measured: 373/680
	// in conv-43), so querying it returns the whole dialogue and buries the few
	// turns that actually answer the question. The topical words after the
	// subject carry the signal (docs 18 §10.9).
	//
	// Variant 1: every content token after the subject ("collect",
	// "jerseys" -> "collect jerseys"), skipping function words.
	if topical := topicalWords(q, subject); topical != "" {
		variants = append(variants, topical)
	}
	// Variant 2: just the head predicate ("collect"), in case the answer turns
	// phrase it without the other topical nouns.
	if predicate != "" {
		variants = append(variants, predicate)
	}

	// De-duplicate and drop anything equal to the original question.
	out := variants[:0]
	seen := map[string]bool{strings.ToLower(q): true}
	for _, v := range variants {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// cleanWord lower-cases a token and strips trailing punctuation and a
// possessive "'s", without mangling words that merely end in "s" ("does" must
// not become "doe").
func cleanWord(tok string) string {
	w := strings.TrimSpace(strings.ToLower(tok))
	w = strings.TrimRight(w, "?.,!:;\"")
	w = strings.TrimSuffix(w, "'s")
	w = strings.TrimSuffix(w, "\u2019s")
	w = strings.TrimRight(w, "?.,!:;\"'")
	return w
}

// topicalWords returns the content words after the subject, joined by spaces.
// It drops the subject itself, question words, function words and possessives
// ("John's" -> skipped) so the resulting query is about the topic, not the
// speaker.
func topicalWords(question, subject string) string {
	tokens := strings.Fields(question)
	stop := map[string]bool{
		"what": true, "which": true, "who": true, "where": true, "when": true,
		"why": true, "how": true, "does": true, "do": true, "did": true,
		"has": true, "have": true, "had": true, "is": true, "are": true,
		"was": true, "were": true, "the": true, "a": true, "an": true,
		"of": true, "to": true, "in": true, "on": true, "at": true, "for": true,
		"his": true, "her": true, "their": true, "he": true, "she": true,
		"they": true, "it": true, "that": true, "this": true, "with": true,
		"from": true, "by": true, "about": true, "into": true, "as": true,
		"be": true, "been": true, "being": true,
	}

	var words []string
	for _, tok := range tokens {
		clean := cleanWord(tok)
		if clean == "" || stop[clean] || clean == subject {
			continue
		}
		words = append(words, clean)
		if len(words) >= 4 { // keep the variant short and topical
			break
		}
	}
	return strings.Join(words, " ")
}

// splitSubjectPredicate separates a question into its subject (the named
// person) and the topical predicate ("collect", "visited").
//
// Capitalisation is the primary signal: LoCoMo questions always spell the
// speaker's name with a capital ("What items does John collect?"), while the
// rest of the question is lower-case. Relying on stopword removal alone picks
// the wrong word ("items" precedes "John"), so the capitalized token wins when
// the original question has one (docs 18 §10.9).
func splitSubjectPredicate(original string) (subject, predicate string) {
	tokens := strings.Fields(original)

	stop := map[string]bool{
		"what": true, "which": true, "who": true, "where": true, "when": true,
		"why": true, "how": true, "does": true, "do": true, "did": true,
		"has": true, "have": true, "had": true, "is": true, "are": true,
		"was": true, "were": true, "the": true, "a": true, "an": true,
		"of": true, "to": true, "in": true, "on": true, "at": true, "for": true,
		"his": true, "her": true, "their": true, "he": true, "she": true,
		"they": true, "it": true, "that": true, "this": true, "with": true,
		"from": true, "by": true, "about": true, "into": true, "as": true,
	}

	subjectIdx := -1
	// Pass 1: the first token that starts with an upper-case letter and is not
	// the sentence-initial question word.
	for i, tok := range tokens {
		clean := cleanWord(tok)
		if clean == "" || i == 0 {
			continue // index 0 is the question word ("What"/"Which")
		}
		// Capitalisation lives on the ORIGINAL token, not the lowered one.
		r := []rune(strings.TrimSpace(tok))
		if len(r) > 0 && r[0] >= 'A' && r[0] <= 'Z' {
			subject, subjectIdx = clean, i
			break
		}
	}
	// Pass 2 fallback: the first non-stopword content token.
	if subject == "" {
		for i, tok := range tokens {
			clean := cleanWord(tok)
			if clean == "" || stop[clean] {
				continue
			}
			subject, subjectIdx = clean, i
			break
		}
	}

	// Predicate: the first content token after the subject.
	for i := subjectIdx + 1; i > 0 && i < len(tokens); i++ {
		clean := cleanWord(tokens[i])
		if clean == "" || stop[clean] || clean == subject {
			continue
		}
		predicate = clean
		break
	}

	return subject, predicate
}

// mergeCandidates de-duplicates candidate memories and keeps the best raw
// similarity per memory, then returns them sorted by that similarity.
func mergeCandidates(cands map[string]scoredCandidate) []scoredCandidate {
	out := make([]scoredCandidate, 0, len(cands))
	for _, c := range cands {
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].raw > out[j].raw })
	return out
}

// scoredCandidate is one retrieved turn with its best similarity score.
type scoredCandidate struct {
	id      string
	content string
	date    string
	raw     float64
}
