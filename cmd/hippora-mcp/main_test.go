package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestWarnLegacyRuntimeEmitsMigrationBoundaryToLogger(t *testing.T) {
	var stderr bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&stderr, nil))

	warnLegacyRuntime(logger)

	output := stderr.String()
	for _, expected := range []string{
		"cmd/hippora-mcp is deprecated",
		"cmd/hippora-core-mcp",
		"separate databases",
		"tool contracts",
		"no automatic data migration",
		"no automatic",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("legacy warning is missing %q: %s", expected, output)
		}
	}
}
