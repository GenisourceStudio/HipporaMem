// Package memoryquality provides deterministic, explainable quality scoring
// for Core Memories (MEM-011). Unlike LLM self-evaluation it uses only stable
// structural signals, so scores are reproducible offline. It never reads or
// prints raw Session content; only Memory metadata and coarse content shape.
package memoryquality

import (
	"strings"
	"unicode/utf8"

	"hippora/internal/core/domain"
)

// Dimensions are the explainable quality dimensions (each 0..1).
type Dimensions struct {
	SourceAttribution     float64 `json:"source_attribution"`
	ContentSpecificity    float64 `json:"content_specificity"`
	TemporalClarity       float64 `json:"temporal_clarity"`
	ProvenanceDensity     float64 `json:"provenance_density"`
	ConfidenceCalibration float64 `json:"confidence_calibration"`
}

// Score is one Memory's explainable quality result.
type Score struct {
	ID         string     `json:"id"`
	Type       string     `json:"type"`
	Overall    float64    `json:"overall"`
	Dimensions Dimensions `json:"dimensions"`
	Signals    []string   `json:"signals"` // short labels explaining each dimension
}

// ScoreMemory computes an explainable quality score for one Memory.
// Weights: source .25, specificity .25, temporal .15, provenance .20, calibration .15.
func ScoreMemory(m domain.Memory) Score {
	d := Dimensions{
		SourceAttribution:     sourceAttribution(m),
		ContentSpecificity:    contentSpecificity(m),
		TemporalClarity:       temporalClarity(m),
		ProvenanceDensity:     provenanceDensity(m),
		ConfidenceCalibration: confidenceCalibration(m),
	}
	overall := .25*d.SourceAttribution + .25*d.ContentSpecificity + .15*d.TemporalClarity + .20*d.ProvenanceDensity + .15*d.ConfidenceCalibration
	return Score{ID: string(m.ID), Type: m.Type, Overall: overall, Dimensions: d, Signals: signals(d)}
}

func sourceAttribution(m domain.Memory) float64 {
	if len(m.CanonicalSourceRefs()) == 0 {
		return 0
	}
	if len(m.CanonicalSourceRefs()) > 1 {
		return 1
	}
	return .8
}

func contentSpecificity(m domain.Memory) float64 {
	content := strings.TrimSpace(m.Content)
	n := utf8.RuneCountInString(content)
	score := 0.0
	switch {
	case n >= 30 && n <= 2000:
		score += .5
	case n >= 10:
		score += .25
	}
	if len(m.Tags) > 0 {
		score += .2
	}
	if len(m.Entities) > 0 {
		score += .2
	}
	if len(m.Metadata) > 0 {
		score += .1
	}
	if score > 1 {
		score = 1
	}
	return score
}

func temporalClarity(m domain.Memory) float64 {
	score := 0.0
	if !m.CreatedAt.IsZero() {
		score += .4
	}
	if !m.UpdatedAt.IsZero() && !m.UpdatedAt.Equal(m.CreatedAt) {
		score += .2
	}
	if m.ValidFrom != nil || m.ValidUntil != nil {
		score += .4
	}
	if score > 1 {
		score = 1
	}
	return score
}

func provenanceDensity(m domain.Memory) float64 {
	refs := len(m.CanonicalSourceRefs())
	score := 0.0
	if refs > 0 {
		score += .5
	}
	if refs > 1 {
		score += .2
	}
	if len(m.Entities) > 0 {
		score += .15
	}
	if len(m.Tags) > 0 {
		score += .15
	}
	if score > 1 {
		score = 1
	}
	return score
}

func confidenceCalibration(m domain.Memory) float64 {
	c := m.Confidence
	if c < 0 || c > 1 {
		return 0
	}
	// Extremes without corroborating evidence are less calibrated.
	if len(m.CanonicalSourceRefs()) == 0 && (c >= .99 || c <= .05) {
		return .3
	}
	return 0.4 + 0.6*c
}

func signals(d Dimensions) []string {
	var out []string
	if d.SourceAttribution == 0 {
		out = append(out, "no_source_ref")
	} else if d.SourceAttribution == 1 {
		out = append(out, "multi_source_ref")
	} else {
		out = append(out, "single_source_ref")
	}
	if d.ContentSpecificity >= .8 {
		out = append(out, "specific_content")
	} else {
		out = append(out, "thin_or_unstructured_content")
	}
	if d.TemporalClarity >= .8 {
		out = append(out, "validity_window_or_rich_timestamps")
	} else {
		out = append(out, "weak_temporal_clarity")
	}
	if d.ProvenanceDensity >= .8 {
		out = append(out, "dense_provenance")
	} else {
		out = append(out, "sparse_provenance")
	}
	if d.ConfidenceCalibration < .4 {
		out = append(out, "uncalibrated_confidence")
	} else {
		out = append(out, "calibrated_confidence")
	}
	return out
}

// Aggregate summarizes a batch of Memory scores for offline evaluation.
type Aggregate struct {
	Memories    int     `json:"memories"`
	MeanOverall float64 `json:"mean_overall"`
	MinOverall  float64 `json:"min_overall"`
	MaxOverall  float64 `json:"max_overall"`
	LowQuality  int     `json:"low_quality"` // overall < 0.4
}

func Summarize(scores []Score) Aggregate {
	if len(scores) == 0 {
		return Aggregate{}
	}
	a := Aggregate{Memories: len(scores), MinOverall: 2, MaxOverall: -1}
	var sum float64
	for _, s := range scores {
		sum += s.Overall
		if s.Overall < a.MinOverall {
			a.MinOverall = s.Overall
		}
		if s.Overall > a.MaxOverall {
			a.MaxOverall = s.Overall
		}
		if s.Overall < 0.4 {
			a.LowQuality++
		}
	}
	a.MeanOverall = sum / float64(len(scores))
	return a
}
