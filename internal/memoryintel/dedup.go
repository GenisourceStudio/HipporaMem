package memoryintel

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
)

// DedupVerdict is the review-oriented outcome of comparing two Memories.
type DedupVerdict string

const (
	DedupDuplicate   DedupVerdict = "duplicate"
	DedupDistinct    DedupVerdict = "distinct"
	DedupNeedsReview DedupVerdict = "needs_review"
)

// DedupEvaluation is an explainable duplicate assessment. Reasons are short
// labels only: no raw Memory content is echoed.
type DedupEvaluation struct {
	Verdict DedupVerdict `json:"verdict"`
	Score   float64      `json:"score"` // 0..1 evidence for "same fact"
	Reasons []string     `json:"reasons"`
}

var (
	wordSplitRE = regexp.MustCompile(`[^\pL\pN]+`)
	hashesRE    = regexp.MustCompile(`\b\d+(?:\.\d+)+\b|\b\d+\b`)
	quotedRE    = regexp.MustCompile(`"[^"]+"|'[^']+'`)
	mixedCaseRE = regexp.MustCompile(`\b[A-Z][A-Za-z0-9]*[A-Z][A-Za-z0-9]*\b`)
	acronymRE   = regexp.MustCompile(`\b[A-Z]{2,}\b`)
)

var stopWords = map[string]bool{
	"the": true, "a": true, "an": true, "of": true, "to": true, "in": true,
	"on": true, "for": true, "and": true, "or": true, "with": true, "is": true,
	"are": true, "was": true, "were": true, "be": true, "been": true, "it": true,
	"this": true, "that": true, "as": true, "at": true, "by": true, "from": true,
	"has": true, "have": true, "had": true, "does": true, "did": true,
}

// attributeCues are predicate markers used to detect "same subject, different
// value" false merges (e.g. prefers tea vs prefers coffee). Longest first.
var attributeCues = []string{
	"decided to use", "runs on", "works with", "lives in", "located in",
	"configured as", "set to", "prefers", "prefer", "uses", "use", "likes",
	"supports", "chose", "has", "called", "named", "is",
}

func normalizeWords(s string) []string {
	parts := wordSplitRE.Split(strings.ToLower(strings.TrimSpace(s)), -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" && !stopWords[p] {
			out = append(out, p)
		}
	}
	return out
}

func wordSet(words []string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, w := range words {
		set[w] = true
	}
	return set
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 0.5 // neutral
	}
	intersection, union := 0, 0
	for k := range a {
		union++
		if b[k] {
			intersection++
		}
	}
	for k := range b {
		if !a[k] {
			union++
		}
	}
	if union == 0 {
		return 0.5
	}
	return float64(intersection) / float64(union)
}

// valueTokens extracts discriminating values: numbers, versions, quoted spans,
// mixed-case product names (SQLite) and upper-case acronyms (WAL).
func valueTokens(s string) []string {
	found := map[string]bool{}
	for _, re := range []*regexp.Regexp{hashesRE, quotedRE, mixedCaseRE, acronymRE} {
		for _, m := range re.FindAllString(s, -1) {
			found[strings.ToLower(strings.Trim(m, `"'`))] = true
		}
	}
	out := make([]string, 0, len(found))
	for v := range found {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// attributeValue returns the first predicate cue and the two nearest
// non-stopword tokens after it. An empty value means no comparable attribute.
func attributeValue(s string) (string, string) {
	all := wordSplitRE.Split(strings.ToLower(s), -1)
	for _, cue := range attributeCues {
		cueWords := strings.Fields(cue)
		for i := 0; i+len(cueWords) <= len(all); i++ {
			match := true
			for j, cw := range cueWords {
				if all[i+j] != cw {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			values := make([]string, 0, 2)
			for k := i + len(cueWords); k < len(all) && len(values) < 2; k++ {
				w := all[k]
				if w == "" || stopWords[w] {
					continue
				}
				values = append(values, w)
			}
			return strings.Join(cueWords, "_"), strings.Join(values, "_")
		}
	}
	return "", ""
}

func negationPolarity(s string) bool {
	for _, w := range wordSplitRE.Split(strings.ToLower(s), -1) {
		switch w {
		case "not", "no", "never", "deprecated", "removed", "instead", "denied":
			return true
		}
	}
	return false
}

func entitySet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, e := range values {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			set[e] = true
		}
	}
	return set
}

func validityOverlaps(a, b domain.Memory) bool {
	var latestFrom, earliestUntil *time.Time
	for _, from := range []*time.Time{a.ValidFrom, b.ValidFrom} {
		if from != nil && (latestFrom == nil || from.After(*latestFrom)) {
			latestFrom = from
		}
	}
	for _, until := range []*time.Time{a.ValidUntil, b.ValidUntil} {
		if until != nil && (earliestUntil == nil || until.Before(*earliestUntil)) {
			earliestUntil = until
		}
	}
	if latestFrom == nil || earliestUntil == nil {
		return true // no upper/lower bound to contradict overlap
	}
	return !latestFrom.After(*earliestUntil)
}

// EvaluateDedup compares two Memories and explains whether they are the same
// fact. Hard guards (different subject/value/type/negation/time) force
// "distinct" even when word overlap is high; this is the false-merge boundary.
func EvaluateDedup(a, b domain.Memory) DedupEvaluation {
	reasons := make([]string, 0, 6)

	contentSim := jaccard(wordSet(normalizeWords(a.Content)), wordSet(normalizeWords(b.Content)))
	ae, be := entitySet(a.Entities), entitySet(b.Entities)
	entitySim := jaccard(ae, be)
	av, bv := wordSet(valueTokens(a.Content)), wordSet(valueTokens(b.Content))
	valueSim := jaccard(av, bv)
	typeSim := 1.0
	ta, errA := ResolveType(a.Type)
	tb, errB := ResolveType(b.Type)
	if errA == nil && errB == nil {
		if ta != tb {
			typeSim = 0
			reasons = append(reasons, "different_canonical_type")
		}
	} else if strings.ToLower(strings.TrimSpace(a.Type)) != strings.ToLower(strings.TrimSpace(b.Type)) {
		typeSim = 0.5
		reasons = append(reasons, "unresolved_type_mismatch")
	}
	negA, negB := negationPolarity(a.Content), negationPolarity(b.Content)
	if negA != negB {
		reasons = append(reasons, "negation_mismatch")
	}
	timeOK := validityOverlaps(a, b)
	if !timeOK {
		reasons = append(reasons, "disjoint_validity_window")
	}
	cueA, valA := attributeValue(a.Content)
	cueB, valB := attributeValue(b.Content)
	attributeConflict := cueA != "" && cueA == cueB && valA != "" && valB != "" && valA != valB
	if attributeConflict {
		reasons = append(reasons, "different_attribute_value")
	}
	subjectConflict := len(ae) > 0 && len(be) > 0 && entitySim == 0
	if subjectConflict {
		reasons = append(reasons, "different_subject_entities")
	}

	score := 0.35*contentSim + 0.20*entitySim + 0.15*valueSim +
		0.10*typeSim + 0.10*boolScore(timeOK) + 0.10*boolScore(negA == negB)
	if score > 1 {
		score = 1
	}
	if score < 0 {
		score = 0
	}

	guarded := typeSim == 0 || !timeOK || negA != negB || attributeConflict || subjectConflict
	verdict := DedupNeedsReview
	switch {
	case guarded:
		verdict = DedupDistinct
	case score >= 0.82:
		verdict = DedupDuplicate
	case score < 0.55:
		verdict = DedupDistinct
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "word_similarity_only")
	}
	reasons = append([]string{fmt.Sprintf("content_similarity=%.2f", contentSim)}, reasons...)
	return DedupEvaluation{Verdict: verdict, Score: score, Reasons: reasons}
}

func boolScore(ok bool) float64 {
	if ok {
		return 1
	}
	return 0
}

// FactKey groups alternative versions of one fact slot: canonical type,
// entities, predicate cue and the content with discriminating values removed.
// It is used by temporal resolution and is deterministic across runs.
func FactKey(m domain.Memory) string {
	typ, err := ResolveType(m.Type)
	if err != nil {
		typ = strings.ToLower(strings.TrimSpace(m.Type))
	}
	ents := make([]string, 0, len(m.Entities))
	for e := range entitySet(m.Entities) {
		ents = append(ents, e)
	}
	sort.Strings(ents)

	cue, _ := attributeValue(m.Content)
	values := wordSet(valueTokens(m.Content))
	signature := make([]string, 0)
	for _, w := range normalizeWords(m.Content) {
		if !values[w] && w != cue {
			signature = append(signature, w)
		}
	}
	sort.Strings(signature)
	return typ + "|" + strings.Join(ents, ",") + "|" + cue + "|" + strings.Join(signature, ",")
}

// validityIncludes reports whether an instant is inside a Memory's factual
// validity window. Nil bounds are open-ended.
func validityIncludes(m domain.Memory, at time.Time) bool {
	if m.ValidFrom != nil && m.ValidFrom.After(at) {
		return false
	}
	if m.ValidUntil != nil && m.ValidUntil.Before(at) {
		return false
	}
	return true
}
