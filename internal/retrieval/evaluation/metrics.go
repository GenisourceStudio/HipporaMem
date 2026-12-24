package evaluation

import (
	"hippora/internal/benchmark"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

type CutoffMetrics struct {
	K int `json:"k"`
	Precision float64 `json:"precision"`
	Recall float64 `json:"recall"`
	NDCG float64 `json:"ndcg"`
	HitRate float64 `json:"hit_rate"`
}

type Metrics struct {
	Queries int `json:"queries"`
	MRR float64 `json:"mrr"`
	AtK []CutoffMetrics `json:"at_k"`
}

type Report struct {
	RunnerVersion string `json:"runner_version,omitempty"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	Metrics Metrics `json:"metrics"`
}

func DatasetFingerprint(dataset Dataset) (string, error) {
	if err := validateDataset(dataset); err != nil { return "", err }
	cases := append([]Case(nil), dataset.Cases...)
	for i := range cases {
		cases[i].RelevantMemoryIDs = append([]string(nil), cases[i].RelevantMemoryIDs...)
		sort.Strings(cases[i].RelevantMemoryIDs)
	}
	sort.Slice(cases, func(i,j int) bool { return cases[i].ID < cases[j].ID })
	payload, err := json.Marshal(cases)
	if err != nil { return "", err }
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func Evaluate(dataset Dataset, predictions []Prediction, cutoffs []int) (Metrics, error) {
	if err := validateDataset(dataset); err != nil { return Metrics{}, err }
	if len(cutoffs) == 0 { return Metrics{}, fmt.Errorf("at least one cutoff is required") }
	seenK := map[int]bool{}
	for _, k := range cutoffs {
		if k < 1 || k > 1000 { return Metrics{}, fmt.Errorf("cutoff %d must be within [1,1000]", k) }
		if seenK[k] { return Metrics{}, fmt.Errorf("duplicate cutoff %d", k) }
		seenK[k] = true
	}
	expected := map[string]Case{}
	for _, c := range dataset.Cases { expected[c.ID] = c }
	actual := map[string]Prediction{}
	for _, p := range predictions {
		if _, ok := expected[p.CaseID]; !ok { return Metrics{}, fmt.Errorf("prediction references unknown case %q", p.CaseID) }
		if _, ok := actual[p.CaseID]; ok { return Metrics{}, fmt.Errorf("duplicate prediction for case %q", p.CaseID) }
		seen := map[string]bool{}
		for _, id := range p.RankedMemoryIDs {
			if id == "" { return Metrics{}, fmt.Errorf("prediction %q contains empty memory ID", p.CaseID) }
			if seen[id] { return Metrics{}, fmt.Errorf("prediction %q contains duplicate memory ID %q", p.CaseID, id) }
			seen[id] = true
		}
		actual[p.CaseID] = p
	}
	if len(actual) != len(expected) { return Metrics{}, fmt.Errorf("prediction count %d does not match query count %d", len(actual), len(expected)) }
	metrics := Metrics{Queries: len(dataset.Cases), AtK: make([]CutoffMetrics, len(cutoffs))}
	for i, k := range cutoffs { metrics.AtK[i].K = k }
	for _, c := range dataset.Cases {
		p := actual[c.ID]
		relevant := map[string]bool{}
		for _, id := range c.RelevantMemoryIDs { relevant[id] = true }
		firstRank := 0
		for rank, id := range p.RankedMemoryIDs { if relevant[id] { firstRank = rank+1; break } }
		if firstRank > 0 { metrics.MRR += 1/float64(firstRank) }
		idealCount := len(relevant)
		for i, k := range cutoffs {
			hits := 0
			for rank := 0; rank < k && rank < len(p.RankedMemoryIDs); rank++ {
				if relevant[p.RankedMemoryIDs[rank]] { hits++ }
			}
			precision := float64(hits)/float64(k)
			recall := float64(hits)/float64(idealCount)
			idcgCount := idealCount
			if idcgCount > k { idcgCount = k }
			idcg := 0.0
			for rank := 0; rank < idcgCount; rank++ { idcg += 1/math.Log2(float64(rank+2)) }
			dcg := 0.0
			for rank := 0; rank < k && rank < len(p.RankedMemoryIDs); rank++ {
				if relevant[p.RankedMemoryIDs[rank]] { dcg += 1/math.Log2(float64(rank+2)) }
			}
			ndcg := 0.0
			if idcg > 0 { ndcg = dcg/idcg }
			m := &metrics.AtK[i]
			m.Precision += precision/float64(len(dataset.Cases))
			m.Recall += recall/float64(len(dataset.Cases))
			m.NDCG += ndcg/float64(len(dataset.Cases))
			if hits > 0 { m.HitRate += 1/float64(len(dataset.Cases)) }
		}
	}
	metrics.MRR /= float64(len(dataset.Cases))
	return metrics, nil
}

func BuildReport(dataset Dataset, predictions []Prediction, kind DatasetKind, cutoffs []int) (Report, error) {
	if err := benchmark.ValidateDatasetKind(kind); err != nil { return Report{}, err }
	fingerprint, err := DatasetFingerprint(dataset)
	if err != nil { return Report{}, err }
	metrics, err := Evaluate(dataset, predictions, cutoffs)
	if err != nil { return Report{}, err }
	return Report{DatasetKind:kind,DatasetVersion:dataset.Version,DatasetFingerprint:fingerprint,Metrics:metrics},nil
}

func validateDataset(dataset Dataset) error {
	if dataset.Version == "" || len(dataset.Cases) == 0 { return fmt.Errorf("valid dataset is required") }
	seen := map[string]bool{}
	for _, c := range dataset.Cases {
		if err := validateCase(c); err != nil { return err }
		if seen[c.ID] { return fmt.Errorf("duplicate case ID %q", c.ID) }
		seen[c.ID] = true
	}
	return nil
}
