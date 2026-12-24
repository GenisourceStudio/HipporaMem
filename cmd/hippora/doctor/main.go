// Command hippora doctor groups read-only health checks: Core SQLite
// integrity audit and runtime prerequisite diagnostics.
//
// Usage:
//
//	hippora doctor                       list available checks
//	hippora doctor integrity -db <path>  read-only Core SQLite integrity audit
//	hippora doctor check                 validate Core runtime prerequisites
package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
)

var subcommands = map[string]string{
	"integrity": "Read-only Core SQLite integrity audit",
	"check":     "Validate Core runtime prerequisites",
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "-help" {
		printHelp()
		return
	}
	name := args[0]
	if _, ok := subcommands[name]; !ok {
		fmt.Fprintf(os.Stderr, "doctor: unknown check %q\n", name)
		printHelp()
		os.Exit(2)
	}
	cmd := exec.Command("go", append([]string{"run", "./cmd/hippora/doctor/" + name}, args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "doctor:", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println("Usage: hippora doctor <check> [args]")
	fmt.Println()
	fmt.Println("Checks:")
	names := make([]string, 0, len(subcommands))
	for n := range subcommands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Printf("  %-10s %s\n", n, subcommands[n])
	}
}
