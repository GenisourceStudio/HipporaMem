// Command core-release generates a deterministic release manifest and
// changelog from git metadata, Core schema version and source checksums
// (UX-006). It never writes to the source tree or creates a commit/tag.
//
//	core-release manifest  [-source-dir .] [-db <core.db>] [-out <file>]
//	core-release changelog [-source-dir .] [-db <core.db>] [-out <file>]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"hippora/internal/ux"
	"hippora/internal/ux/release"
	"hippora/internal/ux/upgrade"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "core-release:", err)
		if ux.IsUsage(err) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, w io.Writer) error {
	command := "manifest"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}
	if command != "manifest" && command != "changelog" {
		return ux.Usage("unknown command %q; use manifest or changelog", command)
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	sourceDir := fs.String("source-dir", ".", "source tree root")
	dbPath := fs.String("db", "", "optional Core database to read schema version from (read-only)")
	schemaOverride := fs.Int("schema-version", 0, "explicit schema version override")
	out := fs.String("out", "", "optional output file")
	if err := fs.Parse(args); err != nil {
		return ux.Usage("parse flags: %v", err)
	}
	if len(fs.Args()) != 0 {
		return ux.Usage("unexpected positional arguments")
	}

	schemaVersion, err := resolveSchemaVersion(ctx, *dbPath, *schemaOverride)
	if err != nil {
		return err
	}
	gitInfo, err := release.LoadGitInfo(ctx, *sourceDir)
	if err != nil {
		return err
	}
	commits, err := release.LoadCommits(ctx, *sourceDir)
	if err != nil {
		commits = nil // git history is optional; checksums and schema are not
	}
	manifest, err := release.Build(release.Input{
		SourceDir: *sourceDir, SchemaVersion: schemaVersion, Git: gitInfo, Commits: commits,
	})
	if err != nil {
		return err
	}

	var text string
	if command == "manifest" {
		text, err = ux.JSONString(manifest)
	} else {
		text = release.RenderChangelog(manifest)
	}
	if err != nil {
		return err
	}
	if *out != "" {
		return os.WriteFile(*out, []byte(text), 0o600)
	}
	_, err = io.WriteString(w, text)
	return err
}

func resolveSchemaVersion(ctx context.Context, dbPath string, override int) (int, error) {
	if override > 0 {
		return override, nil
	}
	if dbPath == "" {
		return upgrade.SupportedSchemaVersion(ctx)
	}
	report, err := upgrade.Inspect(ctx, dbPath)
	if err != nil {
		return 0, err
	}
	if report.SchemaVersion == 0 {
		return 0, fmt.Errorf("cannot read schema version from %s", dbPath)
	}
	return report.SchemaVersion, nil
}
