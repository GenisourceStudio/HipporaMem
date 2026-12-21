// Command core-diagnostics validates Core runtime prerequisites without
// modifying files, databases or network state (UX-004). Endpoint probes are
// opt-in via -network; by default the command is fully offline.
//
//	core-diagnostics [-config <file>] [-network] [-out <file>]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"hippora/internal/ux"
	"hippora/internal/ux/diagnostics"
)

func main() {
	report, err := run(context.Background(), os.Args[1:], os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "core-diagnostics:", err)
		if ux.IsUsage(err) {
			os.Exit(2)
		}
		os.Exit(1)
	}
	if !report.OK {
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) (diagnostics.Report, error) {
	fs := flag.NewFlagSet("core-diagnostics", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "", "config file (default: HIPPORA_CONFIG or ~/.hippora/config.yaml)")
	network := fs.Bool("network", false, "probe gateway and Ollama endpoints (offline by default)")
	timeout := fs.Duration("timeout", 2*time.Second, "per-endpoint probe timeout")
	out := fs.String("out", "", "optional JSON report path")
	if err := fs.Parse(args); err != nil {
		return diagnostics.Report{}, ux.Usage("parse flags: %v", err)
	}
	if len(fs.Args()) != 0 {
		return diagnostics.Report{}, ux.Usage("unexpected positional arguments")
	}
	report, err := diagnostics.Run(ctx, *configPath, diagnostics.Options{Network: *network, Timeout: *timeout})
	if err != nil {
		return report, err
	}
	payload, err := ux.JSONString(report)
	if err != nil {
		return report, err
	}
	if *out != "" {
		return report, os.WriteFile(*out, []byte(payload), 0o600)
	}
	_, err = io.WriteString(w, payload)
	return report, err
}
