// Command core-stress runs an INF-006 concurrency and long-running stress
// drill against a freshly created temporary Core SQLite database. It accepts
// no database path, so it can never touch a production database. Writers add
// memories and their matching operations in one transaction while readers run
// FTS scope searches; a read-only integrity audit closes the drill.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"hippora/internal/ops"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func encodeReport(report ops.StressReport) ([]byte, error) {
	return json.MarshalIndent(report, "", "  ")
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("core-stress", flag.ContinueOnError)
	fs.SetOutput(stderr)
	writers := fs.Int("writers", 4, "number of concurrent writers")
	readers := fs.Int("readers", 2, "number of concurrent readers")
	iterations := fs.Int("iterations", 50, "writes per writer (0 means use default 50)")
	duration := fs.Duration("duration", 0, "soft deadline for the drill (0 means run all iterations)")
	workDir := fs.String("workdir", "", "optional parent directory for the temporary database")
	out := fs.String("out", "", "optional JSON report output path")
	keepDB := false
	fs.BoolVar(&keepDB, "keep-db", false, "keep the temporary database for inspection")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	// Even a caller-supplied workdir gets a private nested directory, so an
	// existing database of the same name can never be opened or overwritten.
	dir := ""
	if *workDir != "" {
		if err := os.MkdirAll(*workDir, 0o700); err != nil {
			fmt.Fprintln(stderr, "core-stress: create workdir:", err)
			return 1
		}
		created, err := os.MkdirTemp(*workDir, "core-stress-")
		if err != nil {
			fmt.Fprintln(stderr, "core-stress: isolate workdir:", err)
			return 1
		}
		dir = created
		if !keepDB {
			defer func() { _ = os.RemoveAll(created) }()
		}
	}

	report, err := ops.RunStress(context.Background(), ops.StressConfig{
		WorkDir:             dir,
		Writers:             *writers,
		Readers:             *readers,
		IterationsPerWriter: *iterations,
		Duration:            *duration,
		KeepDB:              keepDB,
	})
	if err != nil {
		fmt.Fprintln(stderr, "core-stress:", err)
		return 1
	}
	encoded, err := encodeReport(report)
	if err != nil {
		fmt.Fprintln(stderr, "core-stress: encode report:", err)
		return 1
	}
	if *out == "" {
		if _, err := fmt.Fprintln(stdout, string(encoded)); err != nil {
			fmt.Fprintln(stderr, "core-stress: write report:", err)
			return 1
		}
	} else if err := os.WriteFile(*out, append(encoded, '\n'), 0o600); err != nil {
		fmt.Fprintln(stderr, "core-stress: write report file:", err)
		return 1
	}
	if !ops.StressAcceptable(report) {
		fmt.Fprintln(stderr, "core-stress: drill did not meet the acceptance bar")
		return 1
	}
	return 0
}
