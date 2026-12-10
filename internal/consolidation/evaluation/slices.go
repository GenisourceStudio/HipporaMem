package evaluation

import (
	"fmt"
	"sort"
)

type SliceQualityGateConfig struct {
	ByExpectedAction map[string]QualityGates `json:"by_expected_action,omitempty"`
	ByLabel map[string]QualityGates `json:"by_label,omitempty"`
}

type SliceGateFailure struct {
	SliceType string `json:"slice_type"`
	Slice string `json:"slice"`
	GateFailure
}

// EvaluateSliceQualityGates applies explicitly configured gates to report slices.
// Unknown slice names fail fast so configuration typos cannot silently disable gates.
func EvaluateSliceQualityGates(report Report, config SliceQualityGateConfig) ([]SliceGateFailure, error) {
	var failures []SliceGateFailure
	for _, key := range sortedKeys(config.ByExpectedAction) {
		slice, ok := report.ByExpectedAction[key]
		if !ok { return nil, fmt.Errorf("quality gate references unknown expected action slice %q", key) }
		for _, f := range EvaluateQualityGates(slice.Metrics, config.ByExpectedAction[key]) {
			failures = append(failures, SliceGateFailure{SliceType:"expected_action", Slice:key, GateFailure:f})
		}
	}
	for _, key := range sortedKeys(config.ByLabel) {
		slice, ok := report.ByLabel[key]
		if !ok { return nil, fmt.Errorf("quality gate references unknown label slice %q", key) }
		for _, f := range EvaluateQualityGates(slice.Metrics, config.ByLabel[key]) {
			failures = append(failures, SliceGateFailure{SliceType:"label", Slice:key, GateFailure:f})
		}
	}
	sort.Slice(failures, func(i,j int) bool {
		if failures[i].SliceType != failures[j].SliceType { return failures[i].SliceType < failures[j].SliceType }
		if failures[i].Slice != failures[j].Slice { return failures[i].Slice < failures[j].Slice }
		return failures[i].Metric < failures[j].Metric
	})
	return failures,nil
}
