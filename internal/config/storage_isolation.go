package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ValidateCoreDatabaseIsolation rejects configurations where the new Core
// database resolves to the same SQLite file as the legacy storage database.
// The check is deliberately performed before either runtime opens a database.
func ValidateCoreDatabaseIsolation(legacyDBPath, coreDBPath string) error {
	legacyPath, legacyMemory, err := sqliteFilePath(legacyDBPath)
	if err != nil {
		return fmt.Errorf("resolve legacy storage.db_path: %w", err)
	}
	corePath, coreMemory, err := sqliteFilePath(coreDBPath)
	if err != nil {
		return fmt.Errorf("resolve core_server.db_path: %w", err)
	}
	if legacyMemory || coreMemory || legacyPath == "" || corePath == "" {
		return nil
	}

	legacyCanonical, err := canonicalSQLitePath(legacyPath)
	if err != nil {
		return fmt.Errorf("canonicalize legacy storage.db_path: %w", err)
	}
	coreCanonical, err := canonicalSQLitePath(corePath)
	if err != nil {
		return fmt.Errorf("canonicalize core_server.db_path: %w", err)
	}
	if legacyCanonical == coreCanonical {
		return sharedDatabasePathError(legacyDBPath, coreDBPath)
	}

	// Canonical paths catch symlinks and lexical aliases. os.SameFile also
	// catches hard links, where two different paths identify the same inode.
	legacyInfo, legacyErr := os.Stat(legacyPath)
	coreInfo, coreErr := os.Stat(corePath)
	if legacyErr != nil && !os.IsNotExist(legacyErr) {
		return fmt.Errorf("inspect legacy storage.db_path: %w", legacyErr)
	}
	if coreErr != nil && !os.IsNotExist(coreErr) {
		return fmt.Errorf("inspect core_server.db_path: %w", coreErr)
	}
	if legacyErr == nil && coreErr == nil && os.SameFile(legacyInfo, coreInfo) {
		return sharedDatabasePathError(legacyDBPath, coreDBPath)
	}
	return nil
}

func sharedDatabasePathError(legacyDBPath, coreDBPath string) error {
	return fmt.Errorf(
		"core_server.db_path %q resolves to the same SQLite file as legacy storage.db_path %q; configure a separate Core database file",
		coreDBPath,
		legacyDBPath,
	)
}

// sqliteFilePath extracts the filesystem path from a SQLite filename or file:
// URI. In-memory databases do not share a persistent file and are left alone.
func sqliteFilePath(value string) (path string, inMemory bool, err error) {
	value = strings.TrimSpace(value)
	if value == "" || value == ":memory:" {
		return "", true, nil
	}
	if !strings.HasPrefix(value, "file:") {
		return value, false, nil
	}

	uri := strings.TrimPrefix(value, "file:")
	uriPath, rawQuery, hasQuery := strings.Cut(uri, "?")
	if hasQuery {
		query, parseErr := url.ParseQuery(rawQuery)
		if parseErr != nil {
			return "", false, fmt.Errorf("invalid SQLite file URI query: %w", parseErr)
		}
		if strings.EqualFold(query.Get("mode"), "memory") {
			return "", true, nil
		}
	}
	if uriPath == "" || uriPath == ":memory:" {
		return "", true, nil
	}
	decoded, decodeErr := url.PathUnescape(uriPath)
	if decodeErr != nil {
		return "", false, fmt.Errorf("invalid SQLite file URI path: %w", decodeErr)
	}
	if decoded == "" || decoded == ":memory:" {
		return "", true, nil
	}
	return decoded, false, nil
}

// canonicalSQLitePath resolves the longest existing path prefix through
// symlinks, then appends any not-yet-created suffix. This catches aliases even
// when the target database file or its parent directories do not exist yet.
func canonicalSQLitePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current := filepath.Clean(absolute)
	var missing []string
	for {
		resolved, resolveErr := filepath.EvalSymlinks(current)
		if resolveErr == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(resolveErr) {
			return "", resolveErr
		}
		parent := filepath.Dir(current)
		if parent == current {
			return filepath.Clean(absolute), nil
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}
