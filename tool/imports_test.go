package tool

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheToolPackageDoesNotImportI18n pins the boundary issue #396 chose: this
// package returns facts and the interface writes the sentences. A library that
// imported the language switch would make every consumer of it — the agent, the
// sub-agents, the hooks, the eval runner — screen- and language-aware.
func TestTheToolPackageDoesNotImportI18n(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	parsed := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		parsed++
		for _, imp := range file.Imports {
			if strings.Trim(imp.Path.Value, `"`) == "github.com/yusiwen/tinycode/i18n" {
				t.Errorf("%s imports i18n; the tool layer returns data and the interface writes the sentences (issue #396)", name)
			}
		}
	}
	if parsed < 20 {
		t.Fatalf("parsed %d files; the boundary check is vacuous", parsed)
	}
}
