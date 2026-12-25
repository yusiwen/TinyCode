package main

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestDeclaredToolsMatchTheCodebaseRegistry: the coverage matrix must count
// against the same population a reader finds in CODEBASE.md, or "never called"
// would be a statement about this file's list instead of the registry. The
// table is the source of truth; the code-side list is checked against the code
// by tool/documented_tools_test.go.
func TestDeclaredToolsMatchTheCodebaseRegistry(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(thisFile))) // eval/runner -> module root
	data, err := os.ReadFile(filepath.Join(root, "CODEBASE.md"))
	if err != nil {
		t.Fatal(err)
	}
	const heading = "### Complete Tool Name Registry"
	lines := strings.Split(string(data), "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatalf("CODEBASE.md has no %q heading", heading)
	}
	row := regexp.MustCompile("^\\| `([a-z][a-z0-9_]*)` \\|")
	var table []string
	for _, line := range lines[start:] {
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") {
			break
		}
		if m := row.FindStringSubmatch(line); m != nil {
			table = append(table, m[1])
		}
	}
	if len(table) < 20 {
		t.Fatalf("parsed only %d registry rows; the scan is broken, not the code", len(table))
	}
	if strings.Join(table, ",") != strings.Join(declaredTools, ",") {
		t.Errorf("declaredTools differs from CODEBASE.md's registry.\ntable: %v\ncode:  %v", table, declaredTools)
	}
}

// TestCoverageNamesEveryDeclaredTool is the F5 acceptance: a tool with zero
// calls is named rather than omitted, and the distinct counts match the data.
func TestCoverageNamesEveryDeclaredTool(t *testing.T) {
	configs := []configSummary{
		{Name: "build", Mode: "build", Tools: map[string]int{"bash": 3, "read_file": 1}},
		{Name: "plan", Mode: "plan", Tools: map[string]int{"read_file": 2, "mcp_foo_bar": 1}},
	}
	report := baselineReport{Configurations: configs}
	var b strings.Builder
	printCoverage(&b, report)
	out := b.String()
	if !strings.Contains(out, "## What the corpus reaches") {
		t.Fatalf("section missing:\n%s", out)
	}
	for _, tool := range declaredTools {
		if !strings.Contains(out, "`"+tool+"`") {
			t.Errorf("declared tool %q is missing from the coverage table:\n%s", tool, out)
		}
	}
	if !strings.Contains(out, "Never called:") {
		t.Errorf("the never-called line is missing:\n%s", out)
	}
	if !strings.Contains(out, "`apply_patch`") {
		t.Errorf("a zero-call tool is not named:\n%s", out)
	}
	if !strings.Contains(out, "Called outside the registry") || !strings.Contains(out, "`mcp_foo_bar`") {
		t.Errorf("an outside tool is not named:\n%s", out)
	}
	if !strings.Contains(out, "| **distinct** | **2** | **1** | **2** |") {
		t.Errorf("the distinct row does not match the data:\n%s", out)
	}
}
