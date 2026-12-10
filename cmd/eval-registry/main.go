// Command eval-registry queries, verifies, and compares memory evaluation runs.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/benchmark"
)

func main() {
	registry := flag.String("registry", "artifacts/memory-evaluation.jsonl", "shared benchmark registry JSONL")
	command := flag.String("command", "list", "operation: list, inspect, verify, compare, or summarize")
	domain := flag.String("domain", "", "optional evaluation domain filter")
	kind := flag.String("dataset-kind", "", "optional dataset provenance filter")
	version := flag.String("dataset-version", "", "optional dataset version filter")
	runner := flag.String("runner-version", "", "optional runner version filter")
	runID := flag.String("run-id", "", "run ID for inspect or verify")
	baselineID := flag.String("baseline-run-id", "", "baseline run ID for compare")
	candidateID := flag.String("candidate-run-id", "", "candidate run ID for compare")
	gatesPath := flag.String("gates", "", "optional JSON file with domain-specific metric min/max thresholds")
	runIDs := flag.String("run-ids", "", "comma-separated run IDs for repeated evaluation summarize")
	flag.Parse()

	var value any
	var err error
	switch *command {
	case "list":
		value, err = benchmark.QueryRegistry(*registry, benchmark.RunFilter{Domain:*domain,DatasetKind:benchmark.DatasetKind(*kind),DatasetVersion:*version,RunnerVersion:*runner})
	case "inspect", "verify":
		if *runID == "" { fail("-run-id is required for %s", *command) }
		var inspection benchmark.RunInspection
		inspection, err = benchmark.InspectRun(*registry, *runID)
		if err == nil { value = inspection }
	case "compare":
		if *baselineID == "" || *candidateID == "" { fail("-baseline-run-id and -candidate-run-id are required for compare") }
		value, err = compareRegisteredRuns(*registry,*baselineID,*candidateID,*gatesPath)
	case "summarize":
		if *runIDs == "" { fail("-run-ids is required for summarize") }
		value, err = summarizeRegisteredRuns(*registry,*runIDs,*gatesPath)
	default:
		fail("unsupported command %q; expected list, inspect, verify, compare, or summarize", *command)
	}
	if err != nil { fail("%s: %v", *command, err) }
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil { fail("encode result: %v", err) }
	fmt.Fprintln(os.Stdout, string(encoded))
	if result,ok:=value.(comparisonOutput);ok && result.QualityGatePassed!=nil && !*result.QualityGatePassed { os.Exit(1) }
	if result,ok:=value.(repeatedOutput);ok && result.QualityGatePassed!=nil && !*result.QualityGatePassed { os.Exit(1) }
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
