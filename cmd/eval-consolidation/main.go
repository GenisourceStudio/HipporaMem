// Command eval-consolidation evaluates adjudication predictions against a
// versioned synthetic or curated JSONL dataset. It never calls an LLM.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/consolidation/evaluation"
)

func main() {
	datasetPath := flag.String("dataset", "", "JSONL dataset path (default: embedded v1 fixture)")
	predictionsPath := flag.String("predictions", "", "JSONL predictions file (required)")
	jsonPath := flag.String("json", "", "write machine-readable report to this path")
	markdownPath := flag.String("markdown", "", "write Markdown report to this path")
	baselinePath := flag.String("baseline", "", "baseline evaluation report JSON for regression comparison")
	comparisonPath := flag.String("comparison", "", "write baseline comparison JSON to this path")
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
	for _, v := range []struct{name string; value float64}{{"min-action-accuracy",*minAction},{"min-target-accuracy",*minTarget},{"min-survivor-accuracy",*minSurvivor},{"max-brier",*maxBrier},{"max-ece",*maxECE}} { if v.value < -1 || v.value > 1 { fail("-%s must be -1 (disabled) or within [0,1]",v.name) } }
	for _, v := range []struct{name string; value float64}{{"max-mutation-fp",*maxFP},{"max-mutation-fn",*maxFN}} { if v.value < -1 { fail("-%s must be -1 (disabled) or non-negative",v.name) } }
	gates := evaluation.QualityGates{MinActionAccuracy:ptr(*minAction),MinTargetSelectionAccuracy:ptr(*minTarget),MinSurvivorSelectionAccuracy:ptr(*minSurvivor),MaxMutationFalsePositives:ptr(*maxFP),MaxMutationFalseNegatives:ptr(*maxFN),MaxConfidenceBrierScore:ptr(*maxBrier),MaxConfidenceECE:ptr(*maxECE)}
	for _, failure := range evaluation.EvaluateQualityGates(report.Overall,gates) { fmt.Fprintf(os.Stderr,"quality gate failed: %s = %.6f must be %s %.6f\n",failure.Metric,failure.Actual,failure.Operator,failure.Threshold); os.Exit(2) }
	if *jsonPath == "" && *markdownPath == "" && *baselinePath == "" { if err := evaluation.RenderMarkdown(os.Stdout,report); err != nil { fail("render report: %v", err) } }
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
