// Package extractionquality is the MEM-001 extraction-quality evaluation
// harness: given a labeled dataset (per event: the gold candidates a good
// extractor should produce) and a set of predictions (candidate content per
// event), it measures precision, recall, F1, hallucination (extra facts not
// in the gold) and omission (gold facts missed).
//
// Matching is on normalized content (lower-cased, whitespace-collapsed exact
// match, or one normalized text containing the other). Type is reported
// separately as a type-accuracy among matched candidates so a correct text
// with a wrong type is visible instead of hidden.
package extractionquality

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
)

// GoldCandidate is one expected extraction for an event.
type GoldCandidate struct {
	Type    string `json:"type,omitempty"`
	Content string `json:"content"`
}

// DatasetCase is one labeled event: the event text plus the gold candidates.
type DatasetCase struct {
	ID    string          `json:"id"`
	Event string          `json:"event"`
	Gold  []GoldCandidate `json:"gold"`
}

type Dataset struct {
	Version string        `json:"version"`
	Cases   []DatasetCase `json:"cases"`
}

// Prediction is the extractor output for one case: its candidate contents
// (Type optional for type accuracy).
type Prediction struct {
	CaseID     string          `json:"case_id"`
	Candidates []GoldCandidate `json:"candidates"`
}

// Metrics is the extraction quality report.
type Metrics struct {
	Cases             int     `json:"cases"`
	GoldTotal         int     `json:"gold_total"`
	PredTotal         int     `json:"pred_total"`
	Matched           int     `json:"matched"`
	Hallucinated      int     `json:"hallucinated"` // predicted but not in gold
	Omitted           int     `json:"omitted"`      // gold but not predicted
	Precision         float64 `json:"precision"`
	Recall            float64 `json:"recall"`
	F1                float64 `json:"f1"`
	HallucinationRate float64 `json:"hallucination_rate"` // hallucinated / predicted
	OmissionRate      float64 `json:"omission_rate"`      // omitted / gold
	TypeAccuracy      float64 `json:"type_accuracy"`      // matched with same type / matched
	WrongType         int     `json:"wrong_type"`
}

// LoadDataset reads a JSONL dataset: one DatasetCase JSON object per line.
func LoadDataset(r io.Reader) (Dataset, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	var out Dataset
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var c DatasetCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return Dataset{}, fmt.Errorf("decode extraction dataset row: %w", err)
		}
		if c.ID == "" {
			return Dataset{}, fmt.Errorf("extraction dataset case has empty id")
		}
		if len(c.Gold) == 0 {
			return Dataset{}, fmt.Errorf("extraction dataset case %q has no gold candidates", c.ID)
		}
		for _, g := range c.Gold {
			if strings.TrimSpace(g.Content) == "" {
				return Dataset{}, fmt.Errorf("case %q has blank gold content", c.ID)
			}
		}
		if out.Version == "" {
			out.Version = "extraction-quality-v1"
		}
		out.Cases = append(out.Cases, c)
	}
	if err := scanner.Err(); err != nil {
		return Dataset{}, err
	}
	if len(out.Cases) == 0 {
		return Dataset{}, fmt.Errorf("extraction dataset has no cases")
	}
	return out, nil
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func matches(gold, cand string) bool {
	g, c := normalize(gold), normalize(cand)
	if g == "" || c == "" {
		return false
	}
	return g == c || strings.Contains(g, c) || strings.Contains(c, g)
}

// Evaluate compares predictions against the gold set. It returns an error when
// a prediction refers to an unknown case or a case is missing a prediction.
func Evaluate(dataset Dataset, predictions []Prediction) (Metrics, error) {
	byCase := make(map[string]Prediction, len(predictions))
	for _, p := range predictions {
		if _, ok := byCase[p.CaseID]; ok {
			return Metrics{}, fmt.Errorf("duplicate prediction for case %q", p.CaseID)
		}
		byCase[p.CaseID] = p
	}
	known := make(map[string]bool, len(dataset.Cases))
	for _, c := range dataset.Cases {
		known[c.ID] = true
	}
	for id := range byCase {
		if !known[id] {
			return Metrics{}, fmt.Errorf("prediction references unknown case %q", id)
		}
	}

	m := Metrics{Cases: len(dataset.Cases), TypeAccuracy: 1}
	for _, c := range dataset.Cases {
		p, ok := byCase[c.ID]
		if !ok {
			return Metrics{}, fmt.Errorf("missing prediction for case %q", c.ID)
		}
		usedGold := make([]bool, len(c.Gold))
		for _, pc := range p.Candidates {
			m.PredTotal++
			hit := -1
			for i, g := range c.Gold {
				if usedGold[i] {
					continue
				}
				if matches(g.Content, pc.Content) {
					hit = i
					break
				}
			}
			if hit < 0 {
				m.Hallucinated++
				continue
			}
			usedGold[hit] = true
			m.Matched++
			if pc.Type != "" && c.Gold[hit].Type != "" && pc.Type != c.Gold[hit].Type {
				m.WrongType++
			}
		}
		for i := range c.Gold {
			if !usedGold[i] {
				m.Omitted++
			}
			m.GoldTotal++
		}
	}
	if m.PredTotal > 0 {
		m.Precision = float64(m.Matched) / float64(m.PredTotal)
	}
	if m.GoldTotal > 0 {
		m.Recall = float64(m.Matched) / float64(m.GoldTotal)
	}
	if m.Precision+m.Recall > 0 {
		m.F1 = 2 * m.Precision * m.Recall / (m.Precision + m.Recall)
	}
	if m.PredTotal > 0 {
		m.HallucinationRate = float64(m.Hallucinated) / float64(m.PredTotal)
	}
	if m.GoldTotal > 0 {
		m.OmissionRate = float64(m.Omitted) / float64(m.GoldTotal)
	}
	if m.Matched > 0 {
		m.TypeAccuracy = float64(m.Matched-m.WrongType) / float64(m.Matched)
	}
	if math.IsNaN(m.F1) {
		m.F1 = 0
	}
	return m, nil
}

// SortedCaseIDs returns the dataset case IDs sorted (for deterministic output).
func SortedCaseIDs(dataset Dataset) []string {
	ids := make([]string, 0, len(dataset.Cases))
	for _, c := range dataset.Cases {
		ids = append(ids, c.ID)
	}
	sort.Strings(ids)
	return ids
}
