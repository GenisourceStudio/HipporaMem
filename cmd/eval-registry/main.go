// Command eval-registry queries and verifies the shared memory evaluation registry.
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
	command := flag.String("command", "list", "operation: list, inspect, or verify")
	domain := flag.String("domain", "", "optional evaluation domain filter")
	kind := flag.String("dataset-kind", "", "optional dataset provenance filter")
	version := flag.String("dataset-version", "", "optional dataset version filter")
	runner := flag.String("runner-version", "", "optional runner version filter")
	runID := flag.String("run-id", "", "run ID for inspect or verify")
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
	default:
		fail("unsupported command %q; expected list, inspect, or verify", *command)
	}
	if err != nil { fail("%s: %v", *command, err) }
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil { fail("encode result: %v", err) }
	fmt.Fprintln(os.Stdout, string(encoded))
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
