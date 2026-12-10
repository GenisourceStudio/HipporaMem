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
	if *jsonPath == "" && *markdownPath == "" {
		if err := evaluation.RenderMarkdown(os.Stdout,report); err != nil { fail("render report: %v", err) }
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
