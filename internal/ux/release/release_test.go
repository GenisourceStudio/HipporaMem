package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildIsDeterministicAndBounded(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"cmd/core-demo/main.go":           "package main\n",
		"internal/ux/demo/helper.go":      "package demo\n",
		"internal/ux/demo/helper_test.go": "package demo\n",
		"internal/core/domain/memory.go":  "package domain\n",
		"docs/ignored.txt":                "not source\n",
		".gocache/ignored.go":             "package ignored\n",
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
	input := Input{SourceDir: dir, SchemaVersion: 5, Git: GitInfo{
		Commit: strings.Repeat("a", 40), ShortCommit: "aaaaaaaa",
		Describe: "v1.2.3", CommitDate: "2026-01-01T00:00:00Z",
	}}
	first, err := Build(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Build(input)
	if err != nil {
		t.Fatal(err)
	}
	if first.FileCount != 3 || len(first.Files) != 3 {
		t.Fatalf("file count = %d (%v)", first.FileCount, first.Files)
	}
	if !(first.Files[0].Path < first.Files[1].Path) {
		t.Fatal("file records are not sorted")
	}
	sum := sha256.Sum256([]byte("package main\n"))
	if first.Files[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("checksum = %s", first.Files[0].SHA256)
	}
	if first.Generator != Generator || !first.TrackedByGit || first.SchemaVersion != 5 {
		t.Fatalf("manifest metadata = %+v", first)
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "helper_test.go") || strings.Contains(string(encoded), "ignored.txt") {
		t.Fatal("manifest included excluded files")
	}
	secondEncoded, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != string(secondEncoded) {
		t.Fatal("Build output is not deterministic")
	}
}

func TestRenderChangelog(t *testing.T) {
	m := Manifest{
		SchemaVersion: 5, FileCount: 7,
		Git: GitInfo{Commit: strings.Repeat("b", 40), ShortCommit: "bbbbbbbb", Describe: "v2.0.0", CommitDate: "2026-02-02T00:00:00Z"},
		Commits: []Commit{
			{Hash: strings.Repeat("c", 40), Date: "2026-02-02T00:00:00Z", Subject: "add memory inspector"},
			{Hash: strings.Repeat("d", 40), Date: "2026-02-01T00:00:00Z", Subject: "fix explorer paging"},
		},
	}
	md := RenderChangelog(m)
	if !strings.Contains(md, "# Release v2.0.0") || !strings.Contains(md, "add memory inspector") || !strings.Contains(md, "cccccccc") {
		t.Fatalf("changelog = %s", md)
	}
	if RenderChangelog(m) != md {
		t.Fatal("changelog is not deterministic")
	}
	if strings.Contains(md, "BODY_SECRET") {
		t.Fatal("changelog leaked content")
	}
}

func TestLoadGitInfoOutsideRepoIsBestEffort(t *testing.T) {
	info, err := LoadGitInfo(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if info.Commit != "unknown" {
		t.Fatalf("git info = %+v", info)
	}
}
