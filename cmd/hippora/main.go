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
	"inspect":     {"inspector", "Memory browser (browse / view / ...)"},
	"credentials": {"credentials", "Provision and rotate local Agent credentials"},
	"admin":       {"admin", "Offline data management"},
	"pi-audit":    {"pi-audit", "Validate a local Pi Session directory (read-only)"},
	"legacy":      {"legacy", "Legacy Hippora HTTP service (pre-Core runtime)"},
	"legacy-mcp":  {"mcp", "Legacy Hippora MCP server (stdio)"},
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
