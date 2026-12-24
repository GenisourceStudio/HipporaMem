package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCoreDatabaseIsolationRejectsSamePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	err := ValidateCoreDatabaseIsolation(path, path)
	if err == nil || !strings.Contains(err.Error(), "same SQLite file") {
		t.Fatalf("error = %v, want shared SQLite file rejection", err)
	}
}

func TestValidateCoreDatabaseIsolationRejectsNormalizedPathAlias(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "data", "legacy.db")
	core := filepath.Join(dir, "data", "..", "data", ".", "legacy.db")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCoreDatabaseIsolation(legacy, core); err == nil {
		t.Fatal("expected normalized path alias to be rejected")
	}
}

func TestValidateCoreDatabaseIsolationRejectsSQLiteFileURIAlias(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "core database.db")
	uri := "file:" + url.PathEscape(path) + "?cache=shared"
	if err := ValidateCoreDatabaseIsolation(path, uri); err == nil {
		t.Fatalf("expected file URI alias to be rejected: %s", uri)
	}
}

func TestValidateCoreDatabaseIsolationRejectsSymlinkAlias(t *testing.T) {
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(dir, "alias")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	legacy := filepath.Join(realDir, "core.db")
	core := filepath.Join(linkDir, "core.db")
	if err := ValidateCoreDatabaseIsolation(legacy, core); err == nil {
		t.Fatal("expected symlink alias to be rejected")
	}
}

func TestValidateCoreDatabaseIsolationRejectsHardLinkAlias(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "legacy.db")
	core := filepath.Join(dir, "core.db")
	if err := os.WriteFile(legacy, []byte("sqlite placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(legacy, core); err != nil {
		t.Skipf("hard links are unavailable: %v", err)
	}
	if err := ValidateCoreDatabaseIsolation(legacy, core); err == nil {
		t.Fatal("expected hard-link alias to be rejected")
	}
}

func TestValidateCoreDatabaseIsolationAllowsSeparateAndInMemoryDatabases(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "legacy.db")
	core := filepath.Join(dir, "core.db")
	if err := ValidateCoreDatabaseIsolation(legacy, core); err != nil {
		t.Fatalf("separate files should be allowed: %v", err)
	}
	if err := ValidateCoreDatabaseIsolation(":memory:", core); err != nil {
		t.Fatalf("legacy in-memory database should be allowed: %v", err)
	}
	if err := ValidateCoreDatabaseIsolation(legacy, "file:shared?mode=memory&cache=shared"); err != nil {
		t.Fatalf("Core in-memory database should be allowed: %v", err)
	}
}
