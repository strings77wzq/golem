package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modulePrefix = "github.com/strings77wzq/golem/"

// allowedInternalImports defines the exact unidirectional dependency DAG for internal packages.
var allowedInternalImports = map[string]map[string]bool{
	"internal/log":                  {},
	"internal/config":               {},
	"internal/flight":               {},
	"internal/client/db":            {},
	"internal/tool":                 {},
	"internal/tool/exec":            {"internal/tool": true},
	"internal/tool/file":            {"internal/tool": true},
	"internal/tool/think":           {"internal/tool": true},
	"internal/tool/websearch":       {"internal/tool": true},
	"internal/tool/database":        {"internal/client/db": true, "internal/log": true, "internal/tool": true},
	"internal/client/llm":           {"internal/tool": true},
	"internal/client/llm/openai":    {"internal/client/llm": true, "internal/tool": true},
	"internal/client/llm/anthropic": {"internal/client/llm": true, "internal/tool": true},
	"internal/client/llm/ollama":    {"internal/client/llm": true, "internal/client/llm/openai": true, "internal/tool": true},
	"internal/store":                {"internal/client/llm": true},
	"internal/agent": {
		"internal/client/llm": true,
		"internal/config":     true,
		"internal/log":        true,
		"internal/store":      true,
		"internal/tool":       true,
	},
	"internal/transport/mcp":  {"internal/flight": true},
	"internal/transport/http": {"internal/log": true, "internal/store": true},
	"internal/transport/tui":  {"internal/agent": true},
}

func TestArchitectureBoundaries(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "tests" || base == "vendor" || base == "build" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}

		relFile, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		pkgRel := filepath.ToSlash(filepath.Dir(relFile))

		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		for _, imp := range f.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)

			// Bubble Tea UI dependencies are strictly isolated to internal/transport/tui.
			if isBubbleTeaImport(importPath) && pkgRel != "internal/transport/tui" {
				t.Errorf("%s imports UI package %q outside internal/transport/tui", relFile, importPath)
			}

			if !strings.HasPrefix(importPath, modulePrefix) {
				continue
			}
			target := strings.TrimPrefix(importPath, modulePrefix)

			if pkgRel == "cmd/golem" {
				if !strings.HasPrefix(target, "internal/") {
					t.Errorf("%s imports disallowed package %q (cmd/golem may only import internal/)", relFile, target)
				}
				continue
			}

			if !strings.HasPrefix(pkgRel, "internal/") {
				t.Errorf("unexpected Go package outside cmd/golem and internal/: %s", relFile)
				continue
			}

			allowed, known := allowedInternalImports[pkgRel]
			if !known {
				t.Errorf("unregistered internal package %q (%s); register its allowed imports in internal/arch_test.go", pkgRel, relFile)
				continue
			}

			// Allow external black-box test packages (package foo_test) to import their own package.
			if target == pkgRel && strings.HasSuffix(f.Name.Name, "_test") {
				continue
			}

			if !allowed[target] {
				t.Errorf("architecture violation: %s (%s) is not allowed to import %q", pkgRel, relFile, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

func isBubbleTeaImport(importPath string) bool {
	return importPath == "github.com/charmbracelet/bubbletea" ||
		strings.HasPrefix(importPath, "github.com/charmbracelet/bubbletea/") ||
		strings.HasPrefix(importPath, "github.com/charmbracelet/bubbles/") ||
		importPath == "github.com/charmbracelet/lipgloss"
}
