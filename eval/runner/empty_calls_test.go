package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withEmptyCalls(result runResult, count int) runResult {
	result.EmptyCalls = &count
	return result
}

// TestEmptyCallsAreSummarisedAndRendered: the per-attempt count reaches the
// configuration and task summaries, the report's Empty calls column, and the
// per-task cell.
func TestEmptyCallsAreSummarisedAndRendered(t *testing.T) {
	results := []runResult{
		withEmptyCalls(attemptIn("build", "a", 0, true, 3, 100, "final"), 0),
		withEmptyCalls(attemptIn("build", "a", 1, false, 4, 100, "step_limit"), 2),
	}
	report, err := summarise(results, []configuration{{Name: "build"}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := report.Configurations[0]
	if cfg.EmptyCalls == nil || *cfg.EmptyCalls != 2 {
		t.Fatalf("config empty_calls = %v, want 2", cfg.EmptyCalls)
	}
	if len(cfg.Tasks) != 1 || cfg.Tasks[0].EmptyCalls == nil || *cfg.Tasks[0].EmptyCalls != 2 {
		t.Fatalf("task empty_calls = %+v", cfg.Tasks)
	}
	var out strings.Builder
	printMarkdown(&out, report)
	text := out.String()
	if !strings.Contains(text, "| Empty calls |") {
		t.Fatalf("the summary table has no Empty calls column:\n%s", text)
	}
	if !strings.Contains(text, "empty calls 2") {
		t.Fatalf("the per-task cell does not show the count:\n%s", text)
	}
}

// TestRenderOfAnOlderBaselineSaysEmptyNotRecorded: the committed baseline
// predates the count, so -render must say that instead of printing a zero.
func TestRenderOfAnOlderBaselineSaysEmptyNotRecorded(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "baseline.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := renderBaseline(dir); err != nil {
		t.Fatalf("render: %v", err)
	}
	markdown, err := os.ReadFile(filepath.Join(dir, "BASELINE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(markdown), "empty not recorded") {
		t.Fatalf("the old baseline did not say empty calls are not recorded:\n%s", markdown)
	}
}
