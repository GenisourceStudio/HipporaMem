package main

import (
	"math"
	"testing"
	"time"
)

func TestParseScopesAndCutoffs(t *testing.T) {
	scopes, err := parseScopes([]string{"project:p1", "personal:"})
	if err != nil || len(scopes) != 2 {
		t.Fatalf("scopes=%v err=%v", scopes, err)
	}
	if scopes[0].Type != "project" || scopes[0].ID != "p1" {
		t.Fatalf("first scope = %+v", scopes[0])
	}
	if _, err := parseScopes([]string{"bad"}); err == nil {
		t.Fatal("invalid scope must fail")
	}
	cut := parseCutoffs("1,5,10")
	if len(cut) != 3 || cut[0] != 1 || cut[2] != 10 {
		t.Fatalf("cutoffs=%v", cut)
	}
}

func TestCosineAndSummary(t *testing.T) {
	if math.Abs(cosine([]float64{1, 0}, []float64{1, 0})-1) > 1e-9 {
		t.Fatal("cosine self must be 1")
	}
	if cosine([]float64{1, 0}, []float64{0, 1}) != 0 {
		t.Fatal("orthogonal cosine must be 0")
	}
	if cosine(nil, nil) != 0 {
		t.Fatal("empty vectors must yield 0")
	}
	s := summarize([]time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond})
	if s.Samples != 3 || s.MeanMS <= 0 || s.P95MS <= 0 {
		t.Fatalf("summary=%+v", s)
	}
}
