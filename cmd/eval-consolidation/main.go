// Command eval-consolidation evaluates adjudication predictions against a
// versioned synthetic or curated JSONL dataset. It never calls an LLM.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"strings"

	"hippora/internal/consolidation/evaluation"
)

func main() {
	manifestPath := flag.String("manifest", "", "benchmark manifest JSON; runs experiments and exits")
	validateDatasetPath := flag.String("validate-dataset", "", "validate a dataset JSONL and print governance report")
	diffDatasets := flag.String("diff-datasets", "", "compare two dataset JSONL paths: old,new")
	outDir := flag.String("out-dir", "artifacts/consolidation-benchmark", "benchmark report output directory")
	registryPath := flag.String("registry", "artifacts/consolidation-experiments.jsonl", "append-only experiment registry JSONL")
	compareRuns := flag.String("compare-runs", "", "compare two registered run IDs: baseline,candidate")
	datasetPath := flag.String("dataset", "", "JSONL dataset path (default: embedded v1 fixture)")
	predictionsPath := flag.String("predictions", "", "JSONL predictions file (required)")
	jsonPath := flag.String("json", "", "write machine-readable report to this path")
	markdownPath := flag.String("markdown", "", "write Markdown report to this path")
	baselinePath := flag.String("baseline", "", "baseline evaluation report JSON for regression comparison")
	comparisonPath := flag.String("comparison", "", "write baseline comparison JSON to this path")
	sliceGatesPath := flag.String("slice-gates", "", "JSON file with per-action and per-label quality gates")
	repeatedReportsPath := flag.String("repeated-reports", "", "JSON array of evaluation reports from repeated runs")
	repeatedSummaryPath := flag.String("repeated-summary", "", "write repeated-run statistical summary JSON to this path")
	minAction := flag.Float64("min-action-accuracy", -1, "minimum action accuracy [0..1]")
	minTarget := flag.Float64("min-target-accuracy", -1, "minimum target accuracy [0..1]")
	minSurvivor := flag.Float64("min-survivor-accuracy", -1, "minimum survivor accuracy [0..1]")
	maxFP := flag.Float64("max-mutation-fp", -1, "maximum mutation false positives")
	maxFN := flag.Float64("max-mutation-fn", -1, "maximum mutation false negatives")
	maxBrier := flag.Float64("max-brier", -1, "maximum confidence Brier score")
	maxECE := flag.Float64("max-ece", -1, "maximum confidence ECE")
	modelProvider := flag.String("model-provider", "", "model provider metadata")
	modelVersion := flag.String("model-version", "", "model version metadata")
	promptVersion := flag.String("prompt-version", "", "prompt version metadata")
	schemaVersion := flag.String("schema-version", "", "decision schema version metadata")
	bins := flag.Int("calibration-bins", 10, "equal-width ECE bins (1..100)")
	flag.Parse()

	if *validateDatasetPath != "" {
		dataset, err := readDataset(*validateDatasetPath)
		if err != nil { fail("validate dataset: %v", err) }
		result, err := evaluation.ValidateDataset(dataset)
		if err != nil { fail("validate dataset: %v", err) }
		encoded, err := json.MarshalIndent(result, "", "  ")
		if err != nil { fail("encode dataset validation: %v", err) }
		fmt.Fprintln(os.Stdout, string(encoded))
		return
	}
	if *diffDatasets != "" {
		paths := strings.Split(*diffDatasets, ",")
		if len(paths) != 2 || strings.TrimSpace(paths[0]) == "" || strings.TrimSpace(paths[1]) == "" { fail("-diff-datasets requires old,new paths") }
		from, err := readDataset(strings.TrimSpace(paths[0]))
		if err != nil { fail("read old dataset: %v", err) }
		to, err := readDataset(strings.TrimSpace(paths[1]))
		if err != nil { fail("read new dataset: %v", err) }
		diff, err := evaluation.DiffDatasets(from, to)
		if err != nil { fail("diff datasets: %v", err) }
		encoded, err := json.MarshalIndent(diff, "", "  ")
		if err != nil { fail("encode dataset diff: %v", err) }
		fmt.Fprintln(os.Stdout, string(encoded))
		return
	}
	if *manifestPath != "" {
		entries, err := evaluation.RunBenchmarkManifest(*manifestPath, *outDir, *registryPath)
		if err != nil { fail("run benchmark manifest: %v", err) }
		fmt.Printf("completed %d benchmark runs; registry: %s\\n", len(entries), *registryPath)
		return
	}
	if *compareRuns != "" {
		ids := strings.Split(*compareRuns, ",")
		if len(ids) != 2 || strings.TrimSpace(ids[0]) == "" || strings.TrimSpace(ids[1]) == "" { fail("-compare-runs requires exactly baseline,candidate run IDs") }
		comparison, err := evaluation.CompareRegisteredRuns(*registryPath, strings.TrimSpace(ids[0]), strings.TrimSpace(ids[1]))
		if err != nil { fail("compare registered runs: %v", err) }
		encoded, err := json.MarshalIndent(comparison, "", "  ")
		if err != nil { fail("encode registered comparison: %v", err) }
		if *comparisonPath != "" {
			if err := os.WriteFile(*comparisonPath, encoded, 0o644); err != nil { fail("write registered comparison: %v", err) }
		} else { fmt.Fprintln(os.Stdout, string(encoded)) }
		return
	}
	if *predictionsPath == "" { fail("-predictions is required") }
	var dataset evaluation.Dataset
	var err error
	if *datasetPath == "" {
		dataset, err = evaluation.LoadBuiltinDataset()
	} else {
		var f *os.File
		f, err = os.Open(*datasetPath)
		if err == nil { dataset, err = evaluation.LoadJSONL(f); _ = f.Close() }
	}
	if err != nil { fail("load dataset: %v", err) }
	pf, err := os.Open(*predictionsPath)
	if err != nil { fail("open predictions: %v", err) }
	predictions, err := evaluation.LoadPredictionsJSONL(pf)
	_ = pf.Close()
	if err != nil { fail("load predictions: %v", err) }

	report, err := evaluation.BuildReport(dataset, predictions, evaluation.Experiment{
		ModelProvider:*modelProvider, ModelVersion:*modelVersion,
		PromptVersion:*promptVersion, SchemaVersion:*schemaVersion,
	}, *bins)
	if err != nil { fail("evaluate: %v", err) }

	if *jsonPath != "" {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil { fail("encode JSON report: %v", err) }
		if err := os.WriteFile(*jsonPath,b,0o644); err != nil { fail("write JSON report: %v", err) }
	}
	if *markdownPath != "" {
		f, err := os.Create(*markdownPath)
		if err != nil { fail("create Markdown report: %v", err) }
		err = evaluation.RenderMarkdown(f,report)
		closeErr := f.Close()
		if err != nil { fail("render Markdown report: %v", err) }
		if closeErr != nil { fail("close Markdown report: %v", closeErr) }
	}
	if *baselinePath != "" {
		b, readErr := os.ReadFile(*baselinePath)
		if readErr != nil { fail("read baseline report: %v", readErr) }
		var baseline evaluation.Report
		if err := json.Unmarshal(b, &baseline); err != nil { fail("decode baseline report: %v", err) }
		comparison, err := evaluation.CompareReports(baseline, report)
		if err != nil { fail("compare reports: %v", err) }
		encoded, err := json.MarshalIndent(comparison, "", "  ")
		if err != nil { fail("encode comparison: %v", err) }
		if *comparisonPath != "" { if err := os.WriteFile(*comparisonPath, encoded, 0o644); err != nil { fail("write comparison: %v", err) } } else { fmt.Fprintln(os.Stdout, string(encoded)) }
	} else if *comparisonPath != "" { fail("-comparison requires -baseline") }
	ptr := func(v float64) *float64 { if v < 0 { return nil }; return &v }
	for _, v := range []struct{name string; value float64}{{"min-action-accuracy",*minAction},{"min-target-accuracy",*minTarget},{"min-survivor-accuracy",*minSurvivor},{"max-brier",*maxBrier},{"max-ece",*maxECE}} { if math.IsNaN(v.value) || math.IsInf(v.value,0) || (v.value != -1 && (v.value < 0 || v.value > 1)) { fail("-%s must be -1 (disabled) or within [0,1]",v.name) } }
	for _, v := range []struct{name string; value float64}{{"max-mutation-fp",*maxFP},{"max-mutation-fn",*maxFN}} { if math.IsNaN(v.value) || math.IsInf(v.value,0) || (v.value != -1 && v.value < 0) { fail("-%s must be -1 (disabled) or non-negative",v.name) } }
	gates := evaluation.QualityGates{MinActionAccuracy:ptr(*minAction),MinTargetSelectionAccuracy:ptr(*minTarget),MinSurvivorSelectionAccuracy:ptr(*minSurvivor),MaxMutationFalsePositives:ptr(*maxFP),MaxMutationFalseNegatives:ptr(*maxFN),MaxConfidenceBrierScore:ptr(*maxBrier),MaxConfidenceECE:ptr(*maxECE)}
	for _, failure := range evaluation.EvaluateQualityGates(report.Overall,gates) { fmt.Fprintf(os.Stderr,"quality gate failed: %s = %.6f must be %s %.6f\n",failure.Metric,failure.Actual,failure.Operator,failure.Threshold); os.Exit(2) }
	if *sliceGatesPath != "" {
		data, err := os.ReadFile(*sliceGatesPath)
		if err != nil { fail("read slice gates: %v", err) }
		var config evaluation.SliceQualityGateConfig
		if err := json.Unmarshal(data, &config); err != nil { fail("decode slice gates: %v", err) }
		failures, err := evaluation.EvaluateSliceQualityGates(report, config)
		if err != nil { fail("evaluate slice gates: %v", err) }
		if len(failures)>0 {
			for _, f := range failures { fmt.Fprintf(os.Stderr,"slice quality gate failed: %s=%s metric=%s actual=%.6f must be %s %.6f\\n",f.SliceType,f.Slice,f.Metric,f.Actual,f.Operator,f.Threshold) }
			os.Exit(2)
		}
	}
	if *repeatedReportsPath == "" && *repeatedSummaryPath != "" { fail("-repeated-summary requires -repeated-reports") }
	if *repeatedReportsPath != "" {
		data, err := os.ReadFile(*repeatedReportsPath)
		if err != nil { fail("read repeated reports: %v", err) }
		var reports []evaluation.Report
		if err := json.Unmarshal(data, &reports); err != nil { fail("decode repeated reports: %v", err) }
		summary, err := evaluation.SummarizeRepeatedReports(reports)
		if err != nil { fail("summarize repeated reports: %v", err) }
		encoded, err := json.MarshalIndent(summary, "", "  ")
		if err != nil { fail("encode repeated summary: %v", err) }
		if *repeatedSummaryPath != "" { if err := os.WriteFile(*repeatedSummaryPath, encoded, 0o644); err != nil { fail("write repeated summary: %v", err) } } else { fmt.Fprintln(os.Stdout,string(encoded)) }
	}
	if *jsonPath == "" && *markdownPath == "" && *baselinePath == "" { if err := evaluation.RenderMarkdown(os.Stdout,report); err != nil { fail("render report: %v", err) } }
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func readDataset(path string) (evaluation.Dataset, error) {
	f, err := os.Open(path)
	if err != nil { return evaluation.Dataset{}, err }
	defer f.Close()
	return evaluation.LoadJSONL(f)
}
