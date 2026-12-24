package application

import "testing"

func TestDetectIntentCues(t *testing.T) {
	cases := map[string]QueryIntent{
		"Why did we choose SQLite?": IntentWhy,
		"为什么选择 SQLite":              IntentWhy,
		"When did Caroline move?":   IntentWhen,
		"什么时候发生的":                   IntentWhen,
		"Who is Alice?":             IntentEntity,
		"关于 Caroline 的政治倾向":         IntentEntity,
		"The weather is nice":       IntentGeneral,
		"":                          IntentGeneral,
	}
	for q, want := range cases {
		if got := DetectIntent(q); got != want {
			t.Errorf("DetectIntent(%q) = %q, want %q", q, got, want)
		}
	}
	if got := DetectIntent("why did this happen when?"); got != IntentGeneral {
		t.Errorf("conflict should be GENERAL, got %q", got)
	}
}

func TestResolveIntentOverride(t *testing.T) {
	if i, src := ResolveIntent("why", "the weather is nice"); i != IntentWhy || src != "override" {
		t.Fatalf("got %q %q", i, src)
	}
	if i, src := ResolveIntent("", "为什么这样"); i != IntentWhy || src != "auto" {
		t.Fatalf("got %q %q", i, src)
	}
	if i, src := ResolveIntent("bogus", "为什么这样"); i != IntentWhy || src != "auto" {
		t.Fatalf("got %q %q", i, src)
	}
}

func TestIntentWeightsTable(t *testing.T) {
	if IntentWeights(IntentGeneral) != nil {
		t.Fatal("GENERAL must have nil weights (equal)")
	}
	if IntentRouteWeight(IntentGeneral, "fts5") != 1.0 {
		t.Fatal("GENERAL route weight must be 1.0")
	}
	if IntentRouteWeight(IntentWhy, "graph") != 0.4 {
		t.Fatalf("WHY graph = %v", IntentRouteWeight(IntentWhy, "graph"))
	}
	if IntentRouteWeight(IntentWhen, "recency") != 0.4 {
		t.Fatalf("WHEN recency = %v", IntentRouteWeight(IntentWhen, "recency"))
	}
	if IntentRouteWeight(IntentEntity, "entity") != 0.4 {
		t.Fatalf("ENTITY entity = %v", IntentRouteWeight(IntentEntity, "entity"))
	}
	if IntentRouteWeight(IntentWhy, "unknownroute") != 1.0 {
		t.Fatal("unknown route should default to 1.0")
	}
}
