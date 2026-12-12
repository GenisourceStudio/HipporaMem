// Command eval-consolidation evaluates adjudication predictions against a
// versioned synthetic or curated JSONL dataset. It never calls an LLM.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hippora/internal/consolidation/evaluation"
)

func main() {
	manifestPath := flag.String("manifest", "", "benchmark manifest JSON; runs experiments and exits")
	validateDatasetPath := flag.String("validate-dataset", "", "validate a dataset JSONL and print governance report")
	diffDatasets := flag.String("diff-datasets", "", "compare two dataset JSONL paths: old,new")
	annotationReviewPath := flag.String("annotation-review", "", "review two-annotator JSONL annotations against -source-dataset")
	goldReleaseDir := flag.String("gold-release", "", "build and publish a Gold Release directory")
	verifyGoldReleaseDir := flag.String("verify-gold-release", "", "verify a Gold Release directory and its source evidence")
	sourceDatasetPath := flag.String("source-dataset", "", "source dataset JSONL for annotation review or Gold Release")
	annotationsPath := flag.String("annotations", "", "two-annotator JSONL file")
	adjudicationsPath := flag.String("adjudications", "", "adjudications JSON array file")
	goldVersion := flag.String("gold-version", "", "version assigned to the Gold Dataset")
	releasedAt := flag.String("released-at", "", "Gold Release timestamp in RFC3339 format (required for reproducible release)")
	outDir := flag.String("out-dir", "artifacts/consolidation-benchmark", "benchmark report output directory")
	registryPath := flag.String("registry", "artifacts/consolidation-experiments.jsonl", "append-only legacy experiment registry JSONL")
	sharedRegistryPath := flag.String("shared-registry", "", "optional domain-neutral memory evaluation registry JSONL")
	compareRuns := flag.String("compare-runs", "", "compare two registered run IDs: baseline,candidate")
	datasetPath := flag.String("dataset", "", "JSONL dataset path (default: embedded v1 fixture)")
	datasetKind := flag.String("dataset-kind", "", "dataset provenance: synthetic or human_curated (required with -dataset)")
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
	goldCommands := 0
	for _, enabled := range []bool{*annotationReviewPath != "", *goldReleaseDir != "", *verifyGoldReleaseDir != ""} { if enabled { goldCommands++ } }
	if goldCommands > 1 { fail("choose only one of -annotation-review, -gold-release, or -verify-gold-release") }
	if *annotationReviewPath != "" || *goldReleaseDir != "" || *verifyGoldReleaseDir != "" {
		if *sourceDatasetPath == "" || *annotationsPath == "" { fail("annotation and Gold Release commands require -source-dataset and -annotations") }
		source, err := readDataset(*sourceDatasetPath)
		if err != nil { fail("read source dataset: %v", err) }
		annotations, err := readAnnotations(*annotationsPath)
		if err != nil { fail("read annotations: %v", err) }
		if *annotationReviewPath != "" {
			reviews, err := evaluation.ReviewAnnotations(source, annotations)
			if err != nil { fail("review annotations: %v", err) }
			encoded, err := json.MarshalIndent(reviews, "", "  ")
			if err != nil { fail("encode annotation review: %v", err) }
			if err := os.WriteFile(*annotationReviewPath, encoded, 0o644); err != nil { fail("write annotation review: %v", err) }
			fmt.Printf("reviewed %d cases; report: %s\n", len(reviews), *annotationReviewPath)
			return
		}
		adjudications, err := readAdjudications(*adjudicationsPath)
		if err != nil { fail("read adjudications: %v", err) }
		if *goldReleaseDir != "" {
			if strings.TrimSpace(*goldVersion) == "" || strings.TrimSpace(*releasedAt) == "" { fail("-gold-release requires -gold-version and -released-at (RFC3339)") }
			stamp, err := time.Parse(time.RFC3339, *releasedAt)
			if err != nil { fail("parse -released-at: %v", err) }
			release, err := evaluation.BuildGoldRelease(*goldVersion, source, annotations, adjudications, stamp)
			if err != nil { fail("build Gold Release: %v", err) }
			if err := evaluation.WriteGoldRelease(*goldReleaseDir, release); err != nil { fail("write Gold Release: %v", err) }
			fmt.Printf("published Gold Release %s (%d cases): %s\n", release.Manifest.ReleaseID, release.Manifest.CaseCount, *goldReleaseDir)
			return
		}
		if *verifyGoldReleaseDir != "" {
			var release evaluation.GoldRelease
			datasetBytes, err := os.ReadFile(filepath.Join(*verifyGoldReleaseDir, "dataset.json"))
			if err != nil { fail("read released dataset: %v", err) }
			if err := json.Unmarshal(datasetBytes, &release.Dataset); err != nil { fail("decode released dataset: %v", err) }
			manifestBytes, err := os.ReadFile(filepath.Join(*verifyGoldReleaseDir, "manifest.json"))
			if err != nil { fail("read release manifest: %v", err) }
			if err := json.Unmarshal(manifestBytes, &release.Manifest); err != nil { fail("decode release manifest: %v", err) }
			if err := evaluation.VerifyGoldReleaseEvidence(release, source, annotations, adjudications); err != nil { fail("verify Gold Release: %v", err) }
			fmt.Printf("verified Gold Release %s (%d cases)\n", release.Manifest.ReleaseID, release.Manifest.CaseCount)
			return
		}
	}
	if *manifestPath != "" {
		var entries []evaluation.RegistryEntry
		var err error
		if *sharedRegistryPath != "" {
			entries, err = evaluation.RunBenchmarkManifest(*manifestPath, *outDir, *registryPath, *sharedRegistryPath)
		} else {
			entries, err = evaluation.RunBenchmarkManifest(*manifestPath, *outDir, *registryPath)
		}
		if err != nil { fail("run benchmark manifest: %v", err) }
		fmt.Printf("completed %d benchmark runs; registry: %s\n", len(entries), *registryPath)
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
	kind := evaluation.DatasetKind(*datasetKind)
	if *datasetPath == "" {
		if kind != "" && kind != evaluation.DatasetKindSynthetic { fail("embedded fixture only supports -dataset-kind synthetic") }
		kind = evaluation.DatasetKindSynthetic
	} else if kind != evaluation.DatasetKindSynthetic && kind != evaluation.DatasetKindHumanCurated {
		fail("-dataset-kind is required with -dataset and must be synthetic or human_curated")
	}
	pf, err := os.Open(*predictionsPath)
	if err != nil { fail("open predictions: %v", err) }
	predictions, err := evaluation.LoadPredictionsJSONL(pf)
	_ = pf.Close()
	if err != nil { fail("load predictions: %v", err) }

	report, err := evaluation.BuildReportWithDatasetKind(dataset, predictions, evaluation.Experiment{
		ModelProvider:*modelProvider, ModelVersion:*modelVersion,
		PromptVersion:*promptVersion, SchemaVersion:*schemaVersion,
	}, *bins, kind)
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
			for _, f := range failures { fmt.Fprintf(os.Stderr,"slice quality gate failed: %s=%s metric=%s actual=%.6f must be %s %.6f\n",f.SliceType,f.Slice,f.Metric,f.Actual,f.Operator,f.Threshold) }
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

func readAnnotations(path string) ([]evaluation.Annotation, error) {
	f, err := os.Open(path)
	if err != nil { return nil, err }
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var items []evaluation.Annotation
	for line := 1; scanner.Scan(); line++ {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" || strings.HasPrefix(raw, "#") { continue }
		var item evaluation.Annotation
		if err := json.Unmarshal([]byte(raw), &item); err != nil { return nil, fmt.Errorf("decode annotation line %d: %w", line, err) }
		items = append(items, item)
	}
	if err := scanner.Err(); err != nil { return nil, err }
	return items, nil
}

func readAdjudications(path string) ([]evaluation.Adjudication, error) {
	if strings.TrimSpace(path) == "" { return nil, nil }
	data, err := os.ReadFile(path)
	if err != nil { return nil, err }
	var items []evaluation.Adjudication
	if err := json.Unmarshal(data, &items); err != nil { return nil, fmt.Errorf("adjudications must be a JSON array: %w", err) }
	return items, nil
}
