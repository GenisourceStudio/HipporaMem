// Command core-upgrade reports installation/upgrade status and validates
// migration readiness using a disposable copy of the database (UX-005). It
// never upgrades or otherwise mutates the live Core database.
//
//	core-upgrade status          -db <core.db> [-out <file>]
//	core-upgrade check-migration -db <core.db> [-out <file>]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"hippora/internal/ux"
	"hippora/internal/ux/upgrade"
)

func main() {
	ok, err := run(context.Background(), os.Args[1:], os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "core-upgrade:", err)
		if ux.IsUsage(err) {
			os.Exit(2)
		}
		os.Exit(1)
	}
	if !ok {
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) (bool, error) {
	if len(args) == 0 {
		return false, ux.Usage("usage: core-upgrade <status|check-migration> -db <core.db>")
	}
	command := args[0]
	if command != "status" && command != "check-migration" {
		return false, ux.Usage("unknown command %q", command)
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "existing Core database (never written)")
	out := fs.String("out", "", "optional JSON report path")
	if err := fs.Parse(args[1:]); err != nil {
		return false, ux.Usage("parse flags: %v", err)
	}
	if *dbPath == "" {
		return false, ux.Usage("-db is required")
	}
	if len(fs.Args()) != 0 {
		return false, ux.Usage("unexpected positional arguments")
	}

	var payload string
	var ok bool
	var err error
	if command == "status" {
		var report upgrade.StatusReport
		report, err = upgrade.Inspect(ctx, *dbPath)
		if err == nil {
			ok = report.Ready
			payload, err = ux.JSONString(report)
		}
	} else {
		var report upgrade.MigrationReport
		report, err = upgrade.CheckMigration(ctx, *dbPath)
		if err == nil {
			ok = report.OK
			payload, err = ux.JSONString(report)
		}
	}
	if err != nil {
		return false, err
	}
	if *out != "" {
		return ok, os.WriteFile(*out, []byte(payload), 0o600)
	}
	_, err = io.WriteString(w, payload)
	return ok, err
}
