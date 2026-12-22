// Command hippora eval locomo groups LoCoMo benchmark actions:
// run (evidence recall / QA) and summary (read per-conversation reports).
package main

import (
	"fmt"
	"os"
	"os/exec"
)

var actions = map[string]string{
	"run":     "Run LoCoMo evidence recall / QA benchmark against Core retrieval",
	"summary": "Summarize per-conversation LoCoMo JSON reports",
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "-help" {
		fmt.Println("Usage: hippora eval locomo <action> [args]")
		fmt.Println()
		fmt.Println("Actions:")
		for _, name := range []string{"run", "summary"} {
			fmt.Printf("  %-8s %s\n", name, actions[name])
		}
		return
	}
	name := args[0]
	if _, ok := actions[name]; !ok {
		fmt.Fprintf(os.Stderr, "locomo: unknown action %q\n", name)
		os.Exit(2)
	}
	cmd := exec.Command("go", append([]string{"run", "./cmd/hippora/eval/locomo/" + name}, args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "locomo:", err)
		os.Exit(1)
	}
}
