package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withReason(r runResult, reason string) runResult {
	r.Reason = &reason
	return r
}

// TestReasonCountsAreSummarisedAndRendered is the report half of #370: the
// causes a stop records reach the aggregated JSON and the Stops cell, and a
// solved attempt with a non-final stop gets its own section rather than
// disappearing into a stop-only count.
func TestReasonCountsAreSummarisedAndRendered(t *testing.T) {
	results := []runResult{
		withReason(attemptIn("build", "a", 0, true, 3, 100, "error"), "provider_error"),
		withReason(attemptIn("build", "a", 1, true, 4, 100, "budget"), "budget"),
		// A failed attempt with a non-final stop is not the panel's direction,
		// and an old result with no reason is not a recorded class.
		attemptIn("build", "b", 0, false, 2, 10, "error"),
		attemptIn("build", "b", 1, true, 2, 10, "final"),
	}
	report, err := summarise(results, []configuration{{Name: "build"}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := report.Configurations[0]
	if cfg.Reasons["error"]["provider_error"] != 1 || cfg.Reasons["budget"]["budget"] != 1 {
		t.Fatalf("config reasons = %v", cfg.Reasons)
	}
	var cell *taskSummary
	for i := range cfg.Tasks {
		if cfg.Tasks[i].Task == "a" {
			cell = &cfg.Tasks[i]
		}
	}
	if cell == nil || cell.Reasons["error"]["provider_error"] != 1 {
		t.Fatalf("task reasons = %+v", cell)
	}

	var out strings.Builder
	printMarkdown(&out, report)
	text := out.String()
	if !strings.Contains(text, "## Solved with a non-final stop") {
		t.Fatalf("the solved-with-non-final panel is missing:\n%s", text)
	}
	if !strings.Contains(text, "provider_error") || !strings.Contains(text, "budget") {
		t.Fatalf("the panel does not show both stopped-solved attempts:\n%s", text)
	}
	if !strings.Contains(text, "documented expected case") {
		t.Fatalf("the budget case is not called expected:\n%s", text)
	}
	if !strings.Contains(text, "error 2 (provider_error 1, reason not recorded 1)") {
		t.Fatalf("the Stops cell does not separate recorded reasons from missing ones:\n%s", text)
	}
}

// TestReasonMixIsANoteNotAComparabilityGate: a changed cause mix is worth
// saying, but it does not make the two experiments different the way a changed
// budget does. A side that did not record reasons is unknown, never different.
func TestReasonMixIsANoteNotAComparabilityGate(t *testing.T) {
	baseline := reportOf("", outcomeCase{"build", "a", 2, 2})
	baseline.Configurations[0].Reasons = map[string]map[string]int{"error": {"provider_error": 1}}
	current := reportOf("", outcomeCase{"build", "a", 2, 2})
	current.Configurations[0].Reasons = map[string]map[string]int{"error": {"other_error": 1}}

	reg := compareBaselines(baseline, current)
	if !reg.Comparable {
		t.Fatal("a reason mix change must not make the report incomparable")
	}
	if len(reg.ReasonMix) != 1 || !strings.Contains(reg.ReasonMix[0], "provider_error") {
		t.Fatalf("reason mix = %v", reg.ReasonMix)
	}
	var out strings.Builder
	printRegression(&out, reg)
	if !strings.Contains(out.String(), "Reason mix changed") {
		t.Fatalf("the note is not rendered:\n%s", out.String())
	}

	old := reportOf("", outcomeCase{"build", "a", 2, 2}) // no Reasons: an old baseline
	if got := compareBaselines(old, current); len(got.ReasonMix) != 0 {
		t.Fatalf("a missing reason map was treated as a difference: %v", got.ReasonMix)
	}
}

// TestRenderOfAnOlderBaselineSaysReasonNotRecorded: the committed baseline was
// written before reasons existed. Re-rendering it must say so, not invent a
// class for the five error stops it carries.
func TestRenderOfAnOlderBaselineSaysReasonNotRecorded(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	before := string(data)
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
	text := string(markdown)
	if !strings.Contains(text, "error 1 (reason not recorded 1)") {
		t.Fatalf("the old error stop gained a guessed class:\n%s", text)
	}
	if strings.Contains(text, "provider_error") {
		t.Fatalf("an old baseline invented a reason class:\n%s", text)
	}
	again, err := os.ReadFile(filepath.Join("..", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != before {
		t.Fatal("the test rewrote the committed baseline")
	}
}
