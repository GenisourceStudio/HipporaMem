// Command hippora reindex groups derived-index maintenance: FTS rebuild,
// embedding model re-index, and embedding model namespace management.
//
// Usage:
//
//	hippora reindex                    list available maintenance actions
//	hippora reindex fts -db <path>     rebuild memory_fts from canonical memories
//	hippora reindex vector -db <path> -model <tag>   re-embed the vector namespace
//	hippora reindex models -db <path> -action list   list/delete model namespaces
package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
)

var subcommands = map[string]string{
	"fts":    "Rebuild the derived memory_fts index from canonical memories",
	"vector": "Re-embed the vector namespace for a model",
	"models": "List / delete embedding model namespaces",
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "-help" {
		printHelp()
		return
	}
	name := args[0]
	if _, ok := subcommands[name]; !ok {
		fmt.Fprintf(os.Stderr, "reindex: unknown action %q\n", name)
		printHelp()
		os.Exit(2)
	}
	cmd := exec.Command("go", append([]string{"run", "./cmd/hippora/reindex/" + name}, args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "reindex:", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println("Usage: hippora reindex <action> [args]")
	fmt.Println()
	fmt.Println("Actions:")
	names := make([]string, 0, len(subcommands))
	for n := range subcommands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Printf("  %-8s %s\n", n, subcommands[n])
	}
}
