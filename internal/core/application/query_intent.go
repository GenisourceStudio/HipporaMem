package application

import "strings"

// QueryIntent is the lightweight lexical intent category of a retrieval query.
type QueryIntent string

const (
	IntentWhy     QueryIntent = "why"
	IntentWhen    QueryIntent = "when"
	IntentEntity  QueryIntent = "entity"
	IntentGeneral QueryIntent = "general"
)

// DetectIntent classifies a query from keyword cues (Chinese + English). It is
// a bounded heuristic: keyword only, no LLM, no network; a conflicting cue set
// falls back to GENERAL.
func DetectIntent(query string) QueryIntent {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return IntentGeneral
	}
	why := hasIntentCue(q, intentWhyCues)
	when := hasIntentCue(q, intentWhenCues)
	entity := hasIntentCue(q, intentEntityCues)
	hits := 0
	if why {
		hits++
	}
	if when {
		hits++
	}
	if entity {
		hits++
	}
	if hits != 1 {
		return IntentGeneral
	}
	if why {
		return IntentWhy
	}
	if when {
		return IntentWhen
	}
	return IntentEntity
}

// ResolveIntent returns the explicit intent when provided and valid, else
// auto-detects. source is "override" or "auto".
func ResolveIntent(explicit, query string) (QueryIntent, string) {
	if e := normalizeIntent(explicit); e != "" {
		return e, "override"
	}
	return DetectIntent(query), "auto"
}

func normalizeIntent(v string) QueryIntent {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "why":
		return IntentWhy
	case "when":
		return IntentWhen
	case "entity":
		return IntentEntity
	case "general":
		return IntentGeneral
	}
	return ""
}

var intentWhyCues = []string{"why", "reason", "because", "cause", "为什么", "为何", "原因", "理由", "为啥"}
var intentWhenCues = []string{"when", "what time", "which date", "before", "after", "timeline", "什么时候", "何时", "多久", "哪一年", "哪一天"}
var intentEntityCues = []string{"who is", "what is", "which", "where", "谁", "是什么", "关于", "哪个", "哪一位"}

func hasIntentCue(q string, cues []string) bool {
	for _, c := range cues {
		if strings.Contains(q, c) {
			return true
		}
	}
	return false
}

// IntentRouteWeights maps a route name to its multiplier for one intent. A
// missing route (or GENERAL) means 1.0 = the current equal-RRF behavior.
type IntentRouteWeights map[string]float64

var intentWhyWeights = IntentRouteWeights{"fts5": 0.1, "vector": 0.3, "entity": 0.1, "tag": 0.05, "recency": 0.05, "graph": 0.4}
var intentWhenWeights = IntentRouteWeights{"fts5": 0.1, "vector": 0.2, "entity": 0.05, "tag": 0.05, "recency": 0.4, "graph": 0.2}
var intentEntityWeights = IntentRouteWeights{"fts5": 0.15, "vector": 0.25, "entity": 0.4, "tag": 0.1, "recency": 0.05, "graph": 0.05}

// IntentWeights returns the route weight table for the intent. GENERAL
// returns nil (equal weights = current behavior).
func IntentWeights(i QueryIntent) IntentRouteWeights {
	switch i {
	case IntentWhy:
		return intentWhyWeights
	case IntentWhen:
		return intentWhenWeights
	case IntentEntity:
		return intentEntityWeights
	}
	return nil
}

// IntentRouteWeight returns the multiplier for a route under the intent.
func IntentRouteWeight(i QueryIntent, route string) float64 {
	if w, ok := IntentWeights(i)[route]; ok {
		return w
	}
	return 1.0
}
