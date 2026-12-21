// Command hippora is the single entry point for HipporaMem.
// Subcommands are separate tools under cmd/hippora/<name>/ (package main).
//
// Usage:
//
//	hippora                    list available subcommands
//	hippora <subcommand> [..]  run a subcommand (args passed through)
//	hippora help <subcommand>  show a subcommand's -help
//
// Examples:
//
//	hippora serve -config ~/.hippora/config.yaml
//	hippora sync -action sync -db ~/.hippora/core.db -workspace <path> -project-id <id>
//	hippora mcp -config ~/.hippora/config.yaml
//	hippora review -list-plans
package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
)

var subcommands = map[string]struct {
	path string
	desc string
}{
	"serve":       {"core", "Core HTTP service (embeds the Background Worker by default)"},
	"sync":        {"bootstrap", "Pi session sync / audit / status"},
	"mcp":         {"core-mcp", "Canonical Core API over MCP stdio"},
	"review":      {"review", "Approval CLI for Background Worker proposals and plans"},
	"credentials": {"credentials", "Provision and rotate local Agent credentials"},
	"audit":       {"audit", "Read-only audit of Agent session sources (pi/claude_code/codex/cursor/all)"},
	"eval":        {"eval", "Evaluation harness (13 subcommands: locomo, locomo-core, ...)"},
	// Core maintenance / operations (previously standalone core-* binaries).
	"backup":            {"backup", "Consistent SQLite backup (VACUUM INTO)"},
	"export":            {"export", "Portable JSONL export of Core canonical data"},
	"fts-repair":        {"fts-repair", "Rebuild the derived memory_fts index"},
	"graph-rebuild":     {"graph-rebuild", "Backfill automatic weak edges (all types)"},
	"inspector":         {"inspector", "Core-backed read-only memory inspector"},
	"explorer":          {"explorer", "Read-only Memory Explorer (paged / filtered)"},
	"integrity-audit":   {"integrity-audit", "Read-only Core SQLite integrity audit"},
	"memory-quality":    {"memory-quality", "Deterministic memory quality scoring"},
	"raw-backfill":      {"raw-backfill", "Backfill raw_records from Pi session JSONL"},
	"causal-adjudicate": {"causal-adjudicate", "LLM re-adjudication of heuristic causal edges"},
	"release":           {"release", "Deterministic release manifest"},
	"retrieval-debug":   {"retrieval-debug", "Content-free RetrievalTrace print"},
	"runtime-audit":     {"runtime-audit", "HTTP/MCP runtime cutover inventory"},
	"stress":            {"stress", "Concurrency and long-running stress test"},
	"upgrade":           {"upgrade", "Installation / upgrade status and validation"},
	"vector-migrate":    {"vector-migrate", "Embedding model namespace management"},
	"vector-rebuild":    {"vector-rebuild", "Rebuild a model's vector namespace"},
	"diagnostics":       {"diagnostics", "Core runtime prerequisite validation"},
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		if len(args) > 1 && args[0] == "help" {
			if sub, ok := subcommands[args[1]]; ok {
				runSub(args[1], sub.path, []string{"-help"})
			} else {
				fmt.Fprintf(os.Stderr, "hippora: unknown subcommand %q\n", args[1])
				os.Exit(2)
			}
			return
		}
		printHelp()
		return
	}
	name := args[0]
	sub, ok := subcommands[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "hippora: unknown subcommand %q\n", name)
		printHelp()
		os.Exit(2)
	}
	runSub(name, sub.path, args[1:])
}

func runSub(name, path string, args []string) {
	cmd := exec.Command("go", append([]string{"run", "./cmd/hippora/" + path}, args...)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "hippora:", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println("Usage: hippora <subcommand> [args]")
	fmt.Println()
	fmt.Println("Subcommands:")
	names := make([]string, 0, len(subcommands))
	for n := range subcommands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Printf("  %-14s %s\n", n, subcommands[n].desc)
	}
	fmt.Println()
	fmt.Println("Notes:")
	fmt.Println("  - args are passed through (use 'hippora help <subcommand>' for its flags)")
	fmt.Println("  - requires the Go toolchain (subcommands run via 'go run ./cmd/hippora/<name>')")
}
