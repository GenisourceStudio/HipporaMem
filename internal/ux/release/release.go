// Package release builds a deterministic release manifest and changelog from
// git metadata and source checksums (UX-006). Timestamps in git metadata are
// commit timestamps, not build time, so repeated runs over the same tree yield
// byte-identical output.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const Generator = "core-release/1"

// sourcePrefixes bounds the manifest to Core/UX code and its build files.
var sourcePrefixes = []string{
	"cmd/core-", "internal/ux/", "internal/core/", "internal/adapters/sqlitecore/",
	"internal/cutover/", "internal/config/", "internal/httpapi/", "internal/extensions/",
}

// GitInfo is the reproducible git metadata embedded in a manifest.
type GitInfo struct {
	Commit      string `json:"commit"`
	ShortCommit string `json:"short_commit,omitempty"`
	Describe    string `json:"describe,omitempty"`
	CommitDate  string `json:"commit_date,omitempty"`
	Dirty       bool   `json:"dirty"`
}

// Commit is one changelog entry from git history.
type Commit struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

// FileRecord is the checksum of one tracked source file.
type FileRecord struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Manifest is the deterministic release descriptor.
type Manifest struct {
	Generator     string       `json:"generator"`
	SchemaVersion int          `json:"schema_version"`
	Git           GitInfo      `json:"git"`
	Commits       []Commit     `json:"commits"`
	Files         []FileRecord `json:"files"`
	FileCount     int          `json:"file_count"`
	TrackedByGit  bool         `json:"tracked_by_git"`
}

// Input is the complete, injectable input set for Build. Callers (CLI or tests)
// gather git metadata separately; Build itself performs no git or IO beyond the
// source tree it is given.
type Input struct {
	SourceDir     string
	SchemaVersion int
	Git           GitInfo
	Commits       []Commit
}

// Build computes checksums and returns a manifest with stable ordering.
func Build(in Input) (Manifest, error) {
	if strings.TrimSpace(in.SourceDir) == "" {
		return Manifest{}, fmt.Errorf("source directory is required")
	}
	files, err := checksumSource(in.SourceDir)
	if err != nil {
		return Manifest{}, err
	}
	commits := append([]Commit(nil), in.Commits...)
	if len(commits) > 50 {
		commits = commits[:50]
	}
	return Manifest{
		Generator: Generator, SchemaVersion: in.SchemaVersion, Git: in.Git,
		Commits: commits, Files: files, FileCount: len(files),
		TrackedByGit: in.Git.Commit != "" && in.Git.Commit != "unknown",
	}, nil
}

func checksumSource(root string) ([]FileRecord, error) {
	records := []FileRecord{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			base := filepath.Base(path)
			if path != root && (base == ".git" || base == ".gocache" || base == "data" || base == "website") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || !inSourceScope(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		records = append(records, FileRecord{Path: rel, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data))})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("checksum source tree: %w", err)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Path < records[j].Path })
	return records, nil
}

func inSourceScope(rel string) bool {
	for _, prefix := range sourcePrefixes {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

// LoadGitInfo collects reproducible metadata from a git work tree. It never
// modifies the repository. Missing git metadata is reported as "unknown" so a
// source archive can still produce a manifest.
func LoadGitInfo(ctx context.Context, dir string) (GitInfo, error) {
	commit, err := git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return GitInfo{Commit: "unknown"}, nil
	}
	info := GitInfo{Commit: commit, ShortCommit: shortCommit(commit)}
	if describe, err := git(ctx, dir, "describe", "--tags", "--always", "--dirty"); err == nil {
		info.Describe = describe
	}
	if date, err := git(ctx, dir, "show", "-s", "--format=%cI", "HEAD"); err == nil {
		info.CommitDate = date
	}
	if status, err := git(ctx, dir, "status", "--porcelain"); err == nil {
		info.Dirty = strings.TrimSpace(status) != ""
	}
	return info, nil
}

// LoadCommits reads commit subjects since the latest tag (or the latest 50
// commits when no tag exists) for the changelog.
func LoadCommits(ctx context.Context, dir string) ([]Commit, error) {
	tag, tagErr := git(ctx, dir, "describe", "--tags", "--abbrev=0")
	args := []string{"log", "--max-count=50", "--pretty=format:%H%x09%cI%x09%s"}
	if tagErr == nil && strings.TrimSpace(tag) != "" {
		args = append(args, strings.TrimSpace(tag)+"..HEAD")
	}
	output, err := git(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	commits := []Commit{}
	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		commits = append(commits, Commit{Hash: parts[0], Date: parts[1], Subject: parts[2]})
	}
	return commits, nil
}

// RenderChangelog produces Markdown from manifest metadata. It contains only
// git subjects, never Memory content or query text.
func RenderChangelog(m Manifest) string {
	var b strings.Builder
	version := m.Git.Describe
	if version == "" {
		version = m.Git.ShortCommit
	}
	if version == "" {
		version = "unknown"
	}
	fmt.Fprintf(&b, "# Release %s\n\n", version)
	fmt.Fprintf(&b, "- core schema version: %d\n", m.SchemaVersion)
	if m.Git.Commit != "" && m.Git.Commit != "unknown" {
		fmt.Fprintf(&b, "- commit: %s\n", m.Git.ShortCommit)
	}
	if m.Git.CommitDate != "" {
		fmt.Fprintf(&b, "- commit date: %s\n", m.Git.CommitDate)
	}
	fmt.Fprintf(&b, "- source files checksummed: %d\n\n", m.FileCount)
	b.WriteString("## Changes\n\n")
	if len(m.Commits) == 0 {
		b.WriteString("- (no git history available)\n")
		return b.String()
	}
	for _, c := range m.Commits {
		hash := c.Hash
		if len(hash) > 8 {
			hash = hash[:8]
		}
		fmt.Fprintf(&b, "- %s %s (%s)\n", hash, c.Subject, c.Date)
	}
	return b.String()
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := command.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func shortCommit(commit string) string {
	if len(commit) > 8 {
		return commit[:8]
	}
	return commit
}
