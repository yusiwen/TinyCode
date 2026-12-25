package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFailureClassIsAClosedListBeforeItIsPopulated pins roadmap F5's rule: the
// class comes from the outcome first, then from how the run ended, and every
// attempt lands in one of the nine.
func TestFailureClassIsAClosedListBeforeItIsPopulated(t *testing.T) {
	cases := []struct {
		name   string
		result runResult
		want   string
	}{
		{"a passing attempt", runResult{Pass: true, Stop: "final"}, "solved"},
		{"a solved attempt that stopped on budget", runResult{Pass: true, Stop: "budget"}, "solved"},
		{"a wrong fix", runResult{Pass: false, Stop: "final"}, "wrong_fix"},
		{"a harness error", runResult{Pass: false, Stop: "error"}, "error_stop"},
		{"the step limit", runResult{Pass: false, Stop: "step_limit"}, "step_limit"},
		{"a killed attempt", runResult{Pass: false, Killed: true, Stop: "timeout"}, "timeout"},
		{"a budget stop", runResult{Pass: false, Stop: "budget"}, "budget"},
		{"a security block", runResult{Pass: false, Stop: "blocked"}, "refused"},
		{"a cancelled run", runResult{Pass: false, Stop: "cancelled"}, "protocol"},
		{"an empty response", runResult{Pass: false, Stop: "empty_response"}, "protocol"},
		{"no stop at all", runResult{Pass: false}, "protocol"},
		{"a stop outside the vocabulary", runResult{Pass: false, Stop: "invented"}, "protocol"},
		{"edited tests", runResult{TestsModified: true, Pass: false, Stop: "final"}, "tampered"},
		{"edited tests that still passed", runResult{TestsModified: true, Pass: true, Stop: "final"}, "tampered"},
	}
	for _, tc := range cases {
		if got := failureClass(tc.result); got != tc.want {
			t.Errorf("%s: class = %q, want %q", tc.name, got, tc.want)
		}
	}
	// The list is the closed vocabulary: no case may produce a class outside it.
	known := make(map[string]bool, len(failureClasses))
	for _, class := range failureClasses {
		known[class] = true
	}
	for _, tc := range cases {
		if !known[failureClass(tc.result)] {
			t.Errorf("%s produced a class outside the closed list", tc.name)
		}
	}
}

// TestFailureClassCountsShowsZeroes: a class no attempt produced is a fact about
// the corpus and is printed with a zero rather than omitted.
func TestFailureClassCountsShowsZeroes(t *testing.T) {
	results := []runResult{
		{Configuration: "build", Task: "a", Rep: 0, Pass: true, Stop: "final"},
		{Configuration: "build", Task: "a", Rep: 1, Pass: false, Stop: "error"},
		{Configuration: "build", Task: "b", Rep: 0, Pass: false, Stop: "step_limit"},
		{Configuration: "plan", Task: "a", Rep: 0, Pass: false, Stop: "final"},
	}
	counts := failureClassCounts(results, "build")
	if len(counts) != len(failureClasses) {
		t.Fatalf("counts = %v, want every class present", counts)
	}
	for _, class := range failureClasses {
		if _, ok := counts[class]; !ok {
			t.Errorf("class %q is absent from the counts", class)
		}
	}
	if counts["solved"] != 1 || counts["error_stop"] != 1 || counts["step_limit"] != 1 {
		t.Errorf("counts = %v", counts)
	}
	if counts["budget"] != 0 || counts["tampered"] != 0 {
		t.Errorf("a class no attempt produced is not zero: %v", counts)
	}

	// A stored label outside the vocabulary does not vanish: it counts as protocol.
	results = append(results, runResult{Configuration: "build", Task: "c", Rep: 0, Pass: false, Stop: "final", FailureClass: "future_class"})
	if got := failureClassCounts(results, "build")["protocol"]; got != 1 {
		t.Errorf("an unknown stored class counted as protocol = %d, want 1", got)
	}
}

// TestTheReportPrintsEveryFailureClass: the section appears with no zero
// suppressed, so a reader sees which outcomes the corpus did not produce.
func TestTheReportPrintsEveryFailureClass(t *testing.T) {
	results := []runResult{
		attemptIn("build", "a", 0, true, 3, 100, "final"),
		attemptIn("build", "a", 1, false, 5, 200, "error"),
	}
	report, err := summarise(results, []configuration{{Name: "build", Mode: "build"}})
	if err != nil {
		t.Fatal(err)
	}
	report.Configurations[0].PassAtK = nil
	var b strings.Builder
	printFailureClasses(&b, report)
	out := b.String()
	if !strings.Contains(out, "## Failure classes") {
		t.Fatalf("section missing:\n%s", out)
	}
	for _, class := range failureClasses {
		if !strings.Contains(out, "`"+class+"`") {
			t.Errorf("class %q is not printed:\n%s", class, out)
		}
	}
	if !strings.Contains(out, "| `budget` | 0 |") {
		t.Errorf("a zero class is not printed as zero:\n%s", out)
	}
}

// TestRenderAddsFailureClassToAnOlderBaseline: the class is a pure derivation
// from the recorded fields, so a baseline written before F5 gains it on -render,
// and the Markdown carries the two sections the entry asks for.
func TestRenderAddsFailureClassToAnOlderBaseline(t *testing.T) {
	dir := t.TempDir()
	older := baselineReport{
		Reps:   2,
		Runs:   2,
		Models: map[string]int{"m": 2},
		Configurations: []configSummary{{
			Name: "build", Mode: "build", TaskCount: 1, Solved: 1, Runs: 2,
			Tasks: []taskSummary{{Task: "a", Reps: 2, Passes: 1}},
		}},
		Results: []runResult{
			{Configuration: "build", Task: "a", Rep: 0, Pass: true, Stop: "final", Tools: map[string]int{"bash": 1}},
			{Configuration: "build", Task: "a", Rep: 1, Pass: false, Stop: "step_limit"},
		},
	}
	data, err := json.MarshalIndent(older, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "baseline.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := renderBaseline(dir); err != nil {
		t.Fatalf("render: %v", err)
	}
	rendered, err := os.ReadFile(filepath.Join(dir, "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got baselineReport
	if err := json.Unmarshal(rendered, &got); err != nil {
		t.Fatal(err)
	}
	if got.Results[0].FailureClass != "solved" || got.Results[1].FailureClass != "step_limit" {
		t.Fatalf("classes = %q, %q", got.Results[0].FailureClass, got.Results[1].FailureClass)
	}
	classes := got.Configurations[0].FailureClasses
	if classes["solved"] != 1 || classes["step_limit"] != 1 || len(classes) != len(failureClasses) {
		t.Fatalf("failure_classes = %v", classes)
	}
	markdown, err := os.ReadFile(filepath.Join(dir, "BASELINE.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Failure classes", "## What the corpus reaches", "Never called:", "`step_limit`"} {
		if !strings.Contains(string(markdown), want) {
			t.Errorf("the render does not contain %q:\n%s", want, markdown)
		}
	}
}

// TestTheKnobsLineNamesTheStepBudget: the budget every recorded repository
// attempt ended on was not in the knobs block (roadmap F5).
func TestTheKnobsLineNamesTheStepBudget(t *testing.T) {
	report := baselineReport{
		Knobs:          knobs{LimitedBudget: 4000, TimeoutSeconds: 180, MaxSteps: map[string]int{"build": 50, "plan": 20}},
		Configurations: []configSummary{{Name: "build"}, {Name: "plan"}},
	}
	var b strings.Builder
	printKnobs(&b, report)
	out := b.String()
	if !strings.Contains(out, "step budgets") || !strings.Contains(out, "`build` 50") || !strings.Contains(out, "`plan` 20") {
		t.Errorf("the knobs line does not name the step budgets: %q", out)
	}
	if !strings.Contains(out, "`-limited-budget 4000`") {
		t.Errorf("the old knobs are missing: %q", out)
	}
}
