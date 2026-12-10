// Package evaluation provides offline metrics for ranked memory retrieval.
package evaluation

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"hippora/internal/benchmark"
)

type DatasetKind = benchmark.DatasetKind

const (
	DatasetKindSynthetic = benchmark.DatasetKindSynthetic
	DatasetKindHumanCurated = benchmark.DatasetKindHumanCurated
)

type Case struct {
	ID string `json:"id"`
	Query string `json:"query"`
	RelevantMemoryIDs []string `json:"relevant_memory_ids"`
}

type Dataset struct {
	Version string `json:"version"`
	Cases []Case `json:"cases"`
}

type Prediction struct {
	CaseID string `json:"case_id"`
	RankedMemoryIDs []string `json:"ranked_memory_ids"`
}

func LoadJSONL(r io.Reader) (Dataset, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var dataset Dataset
	seen := map[string]bool{}
	for line := 1; scanner.Scan(); line++ {
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 || raw[0] == '#' { continue }
		var item struct { Version string `json:"version,omitempty"`; Case Case `json:"case"` }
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
	if strings.TrimSpace(dataset.Version) == "" { return Dataset{}, errors.New("dataset version is required") }
	if len(dataset.Cases) == 0 { return Dataset{}, errors.New("dataset must contain at least one case") }
	return dataset, nil
}

func validateCase(c Case) error {
	if strings.TrimSpace(c.ID) == "" { return errors.New("case ID is required") }
	if strings.TrimSpace(c.Query) == "" { return fmt.Errorf("case %q query is required", c.ID) }
	if len(c.RelevantMemoryIDs) == 0 { return fmt.Errorf("case %q must contain relevant memory IDs", c.ID) }
	seen := map[string]bool{}
	for _, id := range c.RelevantMemoryIDs {
		if strings.TrimSpace(id) == "" { return fmt.Errorf("case %q contains an empty relevant memory ID", c.ID) }
		if seen[id] { return fmt.Errorf("case %q contains duplicate relevant memory ID %q", c.ID, id) }
		seen[id] = true
	}
	return nil
}

func LoadPredictionsJSONL(r io.Reader) ([]Prediction, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var predictions []Prediction
	for line := 1; scanner.Scan(); line++ {
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 || raw[0] == '#' { continue }
		var prediction Prediction
		if err := json.Unmarshal(raw, &prediction); err != nil { return nil, fmt.Errorf("decode prediction line %d: %w", line, err) }
		predictions = append(predictions, prediction)
	}
	if err := scanner.Err(); err != nil { return nil, err }
	if len(predictions) == 0 { return nil, errors.New("prediction file is empty") }
	return predictions, nil
}
