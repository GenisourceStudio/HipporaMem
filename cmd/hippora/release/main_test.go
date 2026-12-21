package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/ux"
	"hippora/internal/ux/release"
)

func testSource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"cmd/core-demo/main.go":      "package main\n",
		"internal/ux/demo/helper.go": "package demo\n",
	}
	for rel, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReleaseManifestIsDeterministic(t *testing.T) {
	dir := testSource(t)
	args := []string{"manifest", "-source-dir", dir, "-schema-version", "7"}
	var first, second bytes.Buffer
	if err := run(context.Background(), args, &first); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), args, &second); err != nil {
		t.Fatal(err)
	}
	if first.String() != second.String() {
		t.Fatal("manifest output changed between runs")
	}
	var manifest release.Manifest
	if err := json.Unmarshal(first.Bytes(), &manifest); err != nil {
		t.Fatalf("invalid manifest JSON: %s", first.String())
	}
	if manifest.SchemaVersion != 7 || manifest.FileCount != 2 || manifest.TrackedByGit {
		t.Fatalf("manifest = %+v", manifest)
	}
	if !strings.Contains(first.String(), "cmd/core-demo/main.go") {
		t.Fatal("manifest omitted Core CLI source")
	}
}

func TestReleaseChangelogAndUsage(t *testing.T) {
	dir := testSource(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"changelog", "-source-dir", dir, "-schema-version", "5"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "# Release") || !strings.Contains(out.String(), "core schema version: 5") {
		t.Fatalf("changelog = %s", out.String())
	}
	if err := run(context.Background(), []string{"unknown"}, &bytes.Buffer{}); !ux.IsUsage(err) {
		t.Fatalf("want usage error, got %v", err)
	}
}
