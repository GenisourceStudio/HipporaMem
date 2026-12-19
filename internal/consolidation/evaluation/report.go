package evaluation

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

type CaseResult struct {
	CaseID string `json:"case_id"`
	ExpectedAction string `json:"expected_action"`
	PredictedAction string `json:"predicted_action"`
	ExpectedTargets []string `json:"expected_targets,omitempty"`
	PredictedTargets []string `json:"predicted_targets,omitempty"`
	ExpectedSurvivor string `json:"expected_survivor,omitempty"`
	PredictedSurvivor string `json:"predicted_survivor,omitempty"`
	Confidence float64 `json:"confidence"`
	ActionCorrect bool `json:"action_correct"`
	TargetCorrect bool `json:"target_correct"`
	SurvivorCorrect *bool `json:"survivor_correct,omitempty"`
	Labels []string `json:"labels,omitempty"`
}

type SliceMetrics struct {
	Samples int `json:"samples"`
	Metrics Metrics `json:"metrics"`
}

type Report struct {
	GeneratedAt time.Time `json:"generated_at"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	CalibrationBins int `json:"calibration_bins"`
	Experiment Experiment `json:"experiment"`
	Overall Metrics `json:"overall"`
	ByExpectedAction map[string]SliceMetrics `json:"by_expected_action"`
	ByLabel map[string]SliceMetrics `json:"by_label"`
	Failures []CaseResult `json:"failures"`
}

func LoadPredictionsJSONL(r io.Reader) ([]Prediction, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var predictions []Prediction
	for line := 1; scanner.Scan(); line++ {
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 || raw[0] == '#' { continue }
		var p Prediction
		if err := json.Unmarshal(raw, &p); err != nil { return nil, fmt.Errorf("decode prediction line %d: %w", line, err) }
		predictions = append(predictions, p)
	}
	if err := scanner.Err(); err != nil { return nil, err }
	if len(predictions) == 0 { return nil, fmt.Errorf("prediction file is empty") }
	return predictions, nil
}

func BuildReport(dataset Dataset, predictions []Prediction, experiment Experiment, bins int) (Report, error) {
	return BuildReportWithDatasetKind(dataset, predictions, experiment, bins, DatasetKindSynthetic)
}

// BuildReportWithDatasetKind builds a report while explicitly preserving the
// dataset's curation provenance.
func BuildReportWithDatasetKind(dataset Dataset, predictions []Prediction, experiment Experiment, bins int, kind DatasetKind) (Report, error) {
	if err := validateDatasetKind(kind); err != nil { return Report{}, err }
	if experiment.DatasetVersion != "" && experiment.DatasetVersion != dataset.Version {
		return Report{}, fmt.Errorf("experiment dataset version %q does not match loaded dataset %q", experiment.DatasetVersion, dataset.Version)
	}
	experiment.DatasetVersion = dataset.Version
	overall, err := Evaluate(dataset, predictions, bins)
	if err != nil { return Report{}, err }
	predictionByID := make(map[string]Prediction, len(predictions))
	for _, p := range predictions { predictionByID[p.CaseID] = p }

	fingerprint, err := DatasetFingerprint(dataset)
	if err != nil { return Report{}, fmt.Errorf("fingerprint dataset: %w", err) }
	report := Report{
		GeneratedAt: time.Now().UTC(), DatasetKind: kind, DatasetFingerprint: fingerprint, CalibrationBins: bins, Experiment: experiment, Overall: overall,
		ByExpectedAction: map[string]SliceMetrics{}, ByLabel: map[string]SliceMetrics{},
	}
	actionCases := map[string][]Case{}
	actionPredictions := map[string][]Prediction{}
	labelCases := map[string][]Case{}
	labelPredictions := map[string][]Prediction{}
	for _, c := range dataset.Cases {
		p := predictionByID[c.ID]
		action := string(c.ExpectedAction)
		actionCases[action] = append(actionCases[action], c)
		actionPredictions[action] = append(actionPredictions[action], p)
		for _, label := range c.Labels {
			labelCases[label] = append(labelCases[label], c)
			labelPredictions[label] = append(labelPredictions[label], p)
		}
		targetOK := sameStrings(c.ExpectedTargetIDs, p.TargetIDs)
		result := CaseResult{
			CaseID:c.ID, ExpectedAction:action, PredictedAction:string(p.Action),
			ExpectedTargets:c.ExpectedTargetIDs, PredictedTargets:p.TargetIDs,
			ExpectedSurvivor:c.ExpectedSurvivorID, PredictedSurvivor:p.SurvivorID,
			Confidence:p.Confidence, ActionCorrect:c.ExpectedAction==p.Action,
			TargetCorrect:targetOK, Labels:c.Labels,
		}
		if c.ExpectedSurvivorID != "" {
			v := c.ExpectedSurvivorID == p.SurvivorID
			result.SurvivorCorrect = &v
		}
		if !result.ActionCorrect || !result.TargetCorrect || (result.SurvivorCorrect != nil && !*result.SurvivorCorrect) {
			report.Failures = append(report.Failures, result)
		}
	}
	for key, cases := range actionCases {
		m, e := Evaluate(Dataset{Version:dataset.Version,Cases:cases}, actionPredictions[key], bins)
		if e != nil { return Report{}, e }
		report.ByExpectedAction[key] = SliceMetrics{Samples:len(cases),Metrics:m}
	}
	for key, cases := range labelCases {
		m, e := Evaluate(Dataset{Version:dataset.Version,Cases:cases}, labelPredictions[key], bins)
		if e != nil { return Report{}, e }
		report.ByLabel[key] = SliceMetrics{Samples:len(cases),Metrics:m}
	}
	sort.Slice(report.Failures, func(i,j int) bool { return report.Failures[i].CaseID < report.Failures[j].CaseID })
	return report,nil
}

func RenderMarkdown(w io.Writer, r Report) error {
	if _,err:=fmt.Fprintf(w,"# Consolidation Evaluation Report\n\n- Generated: %s\n- Dataset: %s (%s)\n- Model: %s / %s\n- Prompt: %s\n- Schema: %s\n\n",r.GeneratedAt.Format(time.RFC3339),r.Experiment.DatasetVersion,r.DatasetKind,emptyDash(r.Experiment.ModelProvider),emptyDash(r.Experiment.ModelVersion),emptyDash(r.Experiment.PromptVersion),emptyDash(r.Experiment.SchemaVersion));err!=nil{return err}
	if err:=writeMetricsTable(w,"## Overall",r.Overall);err!=nil{return err}
	if _,err:=fmt.Fprintln(w,"\n## By expected action\n\n| Action | Samples | Action Acc. | Target Acc. | Survivor Acc. | FP | FN | Brier | ECE |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|");err!=nil{return err}
	actions:=sortedKeys(r.ByExpectedAction)
	for _,key:=range actions { s:=r.ByExpectedAction[key]; if _,err:=fmt.Fprintf(w,"| %s | %d | %.4f | %.4f | %.4f | %d | %d | %.4f | %.4f |\n",key,s.Samples,s.Metrics.ActionAccuracy,s.Metrics.TargetSelectionAccuracy,s.Metrics.SurvivorSelectionAccuracy,s.Metrics.MutationFalsePositives,s.Metrics.MutationFalseNegatives,s.Metrics.ConfidenceBrierScore,s.Metrics.ConfidenceECE);err!=nil{return err} }
	if _,err:=fmt.Fprintln(w,"\n## By label\n\n| Label | Samples | Action Acc. | Target Acc. | Survivor Acc. | FP | FN | Brier | ECE |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|");err!=nil{return err}
	for _,key:=range sortedKeys(r.ByLabel) { s:=r.ByLabel[key]; if _,err:=fmt.Fprintf(w,"| %s | %d | %.4f | %.4f | %.4f | %d | %d | %.4f | %.4f |\n",key,s.Samples,s.Metrics.ActionAccuracy,s.Metrics.TargetSelectionAccuracy,s.Metrics.SurvivorSelectionAccuracy,s.Metrics.MutationFalsePositives,s.Metrics.MutationFalseNegatives,s.Metrics.ConfidenceBrierScore,s.Metrics.ConfidenceECE);err!=nil{return err} }
	if _,err:=fmt.Fprintf(w,"\n## Error cases (%d)\n\n",len(r.Failures));err!=nil{return err}
	if len(r.Failures)==0 { _,err:=fmt.Fprintln(w,"No mismatches."); return err }
	for _,f:=range r.Failures { if _,err:=fmt.Fprintf(w,"- **%s**: expected `%s`, predicted `%s`; targets expected=%s predicted=%s; survivor expected=%s predicted=%s; confidence=%.3f; labels=%s\n",f.CaseID,f.ExpectedAction,f.PredictedAction,strings.Join(f.ExpectedTargets,","),strings.Join(f.PredictedTargets,","),emptyDash(f.ExpectedSurvivor),emptyDash(f.PredictedSurvivor),f.Confidence,strings.Join(f.Labels,","));err!=nil{return err} }
	return nil
}

func writeMetricsTable(w io.Writer, title string, m Metrics) error {
	_,err:=fmt.Fprintf(w,"%s\n\n| Metric | Value |\n|---|---:|\n| Samples | %d |\n| Action accuracy | %.4f |\n| Target selection accuracy | %.4f |\n| Survivor selection accuracy | %.4f (%d samples) |\n| Mutation false positives | %d |\n| Mutation false negatives | %d |\n| Confidence Brier score | %.4f |\n| Confidence ECE | %.4f |\n",title,m.Total,m.ActionAccuracy,m.TargetSelectionAccuracy,m.SurvivorSelectionAccuracy,m.SurvivorSamples,m.MutationFalsePositives,m.MutationFalseNegatives,m.ConfidenceBrierScore,m.ConfidenceECE)
	return err
}

func sortedKeys[V any](m map[string]V) []string { keys:=make([]string,0,len(m));for k:=range m{keys=append(keys,k)};sort.Strings(keys);return keys }
func emptyDash(s string) string { if s=="" { return "-" }; return s }
