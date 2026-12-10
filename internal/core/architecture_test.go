package core_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestCoreProductionPackagesKeepDependencyDirection(t *testing.T) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok { t.Fatal("resolve architecture test source path") }
	repositoryRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", ".."))
	coreRoot := filepath.Join(repositoryRoot, "internal", "core")

	forbidden := []string{
		"hippora/internal/adapters",
		"hippora/internal/agent",
		"hippora/internal/domainpolicy",
		"hippora/internal/extensions",
		"hippora/internal/httpapi",
		"hippora/internal/mcp",
		"hippora/internal/app",
		"hippora/internal/domain",
	}
	allowedByPackage := map[string]map[string]bool{
		"domain": {},
		"ports": {"hippora/internal/core/domain": true},
		"application": {
			"hippora/internal/core/domain": true,
			"hippora/internal/core/ports": true,
		},
	}

	err := filepath.WalkDir(coreRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if entry.IsDir() { return nil }
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") { return nil }

		relative, err := filepath.Rel(coreRoot, path)
		if err != nil { return err }
		pkg := strings.Split(filepath.ToSlash(relative), "/")[0]
		allowed, known := allowedByPackage[pkg]
		if !known { t.Errorf("unexpected Core production package directory %q", pkg); return nil }

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil { return err }
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil { return err }
			for _, prefix := range forbidden {
				if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
					t.Errorf("%s imports forbidden dependency %q", relative, importPath)
				}
			}
			if strings.HasPrefix(importPath, "hippora/internal/") && !allowed[importPath] {
				t.Errorf("%s imports internal package %q outside its allowed dependency boundary", relative, importPath)
			}
		}
		return nil
	})
	if err != nil { t.Fatalf("scan Core dependency graph: %v", err) }
}
