// Package evaluation provides deterministic, offline metrics for consolidation
// adjudication. It deliberately does not invoke an LLM or persistence adapter.
package evaluation

import (
	"bufio"
	"bytes"
	"encoding/json"
	"embed"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"

	consolidation "hippora/internal/consolidation/domain"
)

//go:embed testdata/consolidation_v1.jsonl
var builtinDataset embed.FS

func LoadBuiltinDataset() (Dataset, error) {
	f, err := builtinDataset.Open("testdata/consolidation_v1.jsonl")
	if err != nil { return Dataset{}, err }
	defer f.Close()
	return LoadJSONL(f)
}

type Case struct {
	ID string `json:"id"`
	Description string `json:"description"`
	ExpectedAction consolidation.Action `json:"expected_action"`
	ExpectedTargetIDs []string `json:"expected_target_ids,omitempty"`
	ExpectedSurvivorID string `json:"expected_survivor_id,omitempty"`
	Labels []string `json:"labels,omitempty"`
}

type Dataset struct {
	Version string `json:"version"`
	Cases []Case `json:"cases"`
}

type Prediction struct {
	CaseID string `json:"case_id"`
	Action consolidation.Action `json:"action"`
	TargetIDs []string `json:"target_ids,omitempty"`
	SurvivorID string `json:"survivor_id,omitempty"`
	Confidence float64 `json:"confidence"`
}

type Experiment struct {
	DatasetVersion string `json:"dataset_version"`
	ModelProvider string `json:"model_provider,omitempty"`
	ModelVersion string `json:"model_version,omitempty"`
	PromptVersion string `json:"prompt_version,omitempty"`
	SchemaVersion string `json:"schema_version,omitempty"`
}

type Metrics struct {
	Total int `json:"total"`
	ActionCorrect int `json:"action_correct"`
	ActionAccuracy float64 `json:"action_accuracy"`
	TargetExactCorrect int `json:"target_exact_correct"`
	TargetSelectionAccuracy float64 `json:"target_selection_accuracy"`
	SurvivorCorrect int `json:"survivor_correct"`
	SurvivorSelectionAccuracy float64 `json:"survivor_selection_accuracy"`
	SurvivorSamples int `json:"survivor_samples"`
	MutationFalsePositives int `json:"mutation_false_positives"`
	MutationFalseNegatives int `json:"mutation_false_negatives"`
	ConfidenceBrierScore float64 `json:"confidence_brier_score"`
	ConfidenceECE float64 `json:"confidence_ece"`
	CalibrationSamples int `json:"calibration_samples"`
}

func LoadJSONL(r io.Reader) (Dataset, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var dataset Dataset
	seen := map[string]bool{}
	for line := 1; scanner.Scan(); line++ {
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 || raw[0] == '#' { continue }
		var item struct {
			Version string `json:"version,omitempty"`
			Case Case `json:"case"`
		}
		if err := json.Unmarshal(raw, &item); err != nil { return Dataset{}, fmt.Errorf("decode dataset line %d: %w", line, err) }
		if item.Version != "" {
			if dataset.Version != "" && dataset.Version != item.Version { return Dataset{}, fmt.Errorf("dataset version changes on line %d", line) }
			dataset.Version = item.Version
		}
		if err := validateCase(item.Case); err != nil { return Dataset{}, fmt.Errorf("invalid case on line %d: %w", line, err) }
		if seen[item.Case.ID] { return Dataset{}, fmt.Errorf("duplicate case ID %q", item.Case.ID) }
		seen[item.Case.ID] = true
		dataset.Cases = append(dataset.Cases, item.Case)
	}
	if err := scanner.Err(); err != nil { return Dataset{}, err }
	if dataset.Version == "" { return Dataset{}, errors.New("dataset version is required") }
	if len(dataset.Cases) == 0 { return Dataset{}, errors.New("dataset must contain at least one case") }
	return dataset, nil
}

func Evaluate(dataset Dataset, predictions []Prediction, calibrationBins int) (Metrics, error) {
	if dataset.Version == "" || len(dataset.Cases) == 0 { return Metrics{}, errors.New("valid dataset is required") }
	if calibrationBins < 1 || calibrationBins > 100 { return Metrics{}, errors.New("calibration bins must be within [1,100]") }
	expected := make(map[string]Case, len(dataset.Cases))
	for _, c := range dataset.Cases {
		if err := validateCase(c); err != nil { return Metrics{}, err }
		if _, ok := expected[c.ID]; ok { return Metrics{}, fmt.Errorf("duplicate case ID %q", c.ID) }
		expected[c.ID] = c
	}
	actual := make(map[string]Prediction, len(predictions))
	for _, p := range predictions {
		if _, ok := expected[p.CaseID]; !ok { return Metrics{}, fmt.Errorf("prediction references unknown case %q", p.CaseID) }
		if _, ok := actual[p.CaseID]; ok { return Metrics{}, fmt.Errorf("duplicate prediction for case %q", p.CaseID) }
		if math.IsNaN(p.Confidence) || math.IsInf(p.Confidence, 0) || p.Confidence < 0 || p.Confidence > 1 { return Metrics{}, fmt.Errorf("invalid confidence for case %q", p.CaseID) }
		if !validAction(p.Action) { return Metrics{}, fmt.Errorf("invalid predicted action %q", p.Action) }
		actual[p.CaseID] = p
	}
	if len(actual) != len(expected) { return Metrics{}, fmt.Errorf("prediction count %d does not match dataset case count %d", len(actual), len(expected)) }

	m := Metrics{Total:len(dataset.Cases), CalibrationSamples:len(dataset.Cases)}
	type bin struct { count int; confidence, accuracy float64 }
	bins := make([]bin, calibrationBins)
	var brier float64
	for _, c := range dataset.Cases {
		p := actual[c.ID]
		actionOK := p.Action == c.ExpectedAction
		if actionOK { m.ActionCorrect++ }
		targetOK := sameStrings(p.TargetIDs, c.ExpectedTargetIDs)
		if targetOK { m.TargetExactCorrect++ }
		if c.ExpectedSurvivorID != "" {
			m.SurvivorSamples++
			if p.SurvivorID == c.ExpectedSurvivorID { m.SurvivorCorrect++ }
		}
		expectedMutates := mutating(c.ExpectedAction)
		predictedMutates := mutating(p.Action)
		if predictedMutates && !expectedMutates { m.MutationFalsePositives++ }
		if !predictedMutates && expectedMutates { m.MutationFalseNegatives++ }
		outcome := 0.0
		if actionOK { outcome = 1 }
		brier += (p.Confidence - outcome) * (p.Confidence - outcome)
		idx := int(p.Confidence * float64(calibrationBins))
		if idx == calibrationBins { idx-- }
		bins[idx].count++
		bins[idx].confidence += p.Confidence
		bins[idx].accuracy += outcome
	}
	n := float64(m.Total)
	m.ActionAccuracy = float64(m.ActionCorrect)/n
	m.TargetSelectionAccuracy = float64(m.TargetExactCorrect)/n
	if m.SurvivorSamples > 0 { m.SurvivorSelectionAccuracy = float64(m.SurvivorCorrect)/float64(m.SurvivorSamples) }
	m.ConfidenceBrierScore = brier/n
	for _, b := range bins {
		if b.count == 0 { continue }
		m.ConfidenceECE += float64(b.count)/n * math.Abs(b.accuracy/float64(b.count)-b.confidence/float64(b.count))
	}
	return m, nil
}

func validateCase(c Case) error {
	if c.ID == "" { return errors.New("case ID is required") }
	if c.Description == "" { return fmt.Errorf("case %q description is required", c.ID) }
	if !validAction(c.ExpectedAction) { return fmt.Errorf("case %q has invalid expected action %q", c.ID, c.ExpectedAction) }
	if c.ExpectedAction == consolidation.ActionCreate || c.ExpectedAction == consolidation.ActionNoop {
		if len(c.ExpectedTargetIDs) != 0 { return fmt.Errorf("case %q: create/noop must not expect targets", c.ID) }
	}
	return nil
}

func validAction(a consolidation.Action) bool {
	switch a {
	case consolidation.ActionCreate, consolidation.ActionUpdate, consolidation.ActionMerge,
		consolidation.ActionRelate, consolidation.ActionNoop, consolidation.ActionConflict:
		return true
	default: return false
	}
}

func mutating(a consolidation.Action) bool {
	return a == consolidation.ActionCreate || a == consolidation.ActionUpdate ||
		a == consolidation.ActionMerge || a == consolidation.ActionRelate
}

func sameStrings(a, b []string) bool {
	aa, bb := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(aa); sort.Strings(bb)
	if len(aa) != len(bb) { return false }
	for i := range aa { if aa[i] != bb[i] { return false } }
	return true
}
