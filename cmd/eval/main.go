// Command eval is the standalone evaluation entry point for HipporaMem.
// It groups all benchmark / quality tooling under one command; each tool is a
// subcommand implemented in cmd/eval/<name>/ (package main).
//
// Usage:
//
//	eval                       list available subcommands
//	eval <subcommand> [args]   run a subcommand (passes args through)
//	eval help <subcommand>     show a subcommand's -help
//
// Examples:
//
//	eval locomo-core -dataset data/locomo/locomo10.json -sample conv-26 -top-k 10 -vector ollama -qa -qa-rerank
//	eval hybrid-recall -db <core.db> -dataset <labeled.jsonl>
//	eval suite -suite cmd/eval/suite/suite.example.json
package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
)

var subcommands = map[string]string{
	"consolidation":      "Consolidation adjudication evaluation (predictions vs gold)",
	"context-quality":    "Core ContextBundle contract quality metrics",
	"extraction-quality": "Extraction precision/recall/F1 vs labeled dataset",
	"hybrid-recall":      "RET-005 hybrid retrieval Recall@10 admission",
	"locomo":             "Parse and inspect the LoCoMo dataset",
	"locomo-core":        "LoCoMo evidence recall / QA accuracy against Core retrieval",
	"locomo-summary":     "Summarize per-conversation LoCoMo JSON reports",
	"registry":           "Query / verify / compare memory evaluation runs",
	"reranker-recall":    "RET-005 cross-encoder reranker admission",
	"retrieval":          "Read-only retrieval benchmark (manifest + dataset)",
	"rrf-fusion":         "Single-route vs RRF fusion comparison",
	"suite":              "Offline evaluation orchestrator (JSON step list)",
	"vector-ann":         "Exact SQLite vector route vs HNSW ANN comparison",
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		if len(args) > 1 && args[0] == "help" {
			runSub(args[1], []string{"-help"})
			return
		}
		printHelp()
		return
	}
	name := args[0]
	if _, ok := subcommands[name]; !ok {
		fmt.Fprintf(os.Stderr, "eval: unknown subcommand %q\n", name)
		printHelp()
		os.Exit(2)
	}
	runSub(name, args[1:])
}

func runSub(name string, args []string) {
	cmd := exec.Command("go", append([]string{"run", "./cmd/eval/" + name}, args...)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "eval:", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println("Usage: eval <subcommand> [args]")
	fmt.Println()
	fmt.Println("Subcommands:")
	names := make([]string, 0, len(subcommands))
	for n := range subcommands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Printf("  %-20s %s\n", n, subcommands[n])
	}
	fmt.Println()
	fmt.Println("Notes:")
	fmt.Println("  - args are passed through to the subcommand (use 'eval help <subcommand>' for its flags)")
	fmt.Println("  - requires the Go toolchain (subcommands run via 'go run ./cmd/eval/<name>')")
}
