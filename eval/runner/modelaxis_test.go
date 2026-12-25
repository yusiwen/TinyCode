package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPassCaretKIsEveryAttemptSolving pins pass^k against a hand-worked cell: k=1
// equals pass@1, and k=2 is "both attempts solved", not "at least one".
func TestPassCaretKIsEveryAttemptSolving(t *testing.T) {
	byTask := map[string][]runResult{
		"a": {{Pass: true}, {Pass: true}},   // 2/2
		"b": {{Pass: true}, {Pass: false}},  // 1/2
		"c": {{Pass: false}, {Pass: false}}, // 0/2
	}
	cells := passCaretK(byTask, 2)
	if len(cells) != 2 {
		t.Fatalf("cells = %v", cells)
	}
	// k=1: per-task pass rate averaged = (1 + 0.5 + 0)/3 = 0.5
	if cells[0].Pass != 0.5 {
		t.Errorf("pass^1 = %v, want 0.5", cells[0].Pass)
	}
	// k=2: C(c,2)/C(2,2) = 1, 0, 0 → 1/3
	if got := cells[1].Pass; got < 0.333 || got > 0.334 {
		t.Errorf("pass^2 = %v, want 1/3", got)
	}
	// pass@2 is the positive counterpart: at least one of two, not both.
	atLeastOne := passAtK(byTask, 2)
	if atLeastOne[1].Pass < 0.666 || atLeastOne[1].Pass > 0.667 {
		t.Errorf("pass@2 = %v, want 2/3", atLeastOne[1].Pass)
	}
}

// TestPassCaretKAveragesOnlyTasksWithEnoughAttempts: a task with one attempt says
// nothing about k=2, the same rule pass@k follows.
func TestPassCaretKAveragesOnlyTasksWithEnoughAttempts(t *testing.T) {
	byTask := map[string][]runResult{
		"a": {{Pass: true}},
		"b": {{Pass: true}, {Pass: true}},
	}
	cells := passCaretK(byTask, 2)
	if len(cells) != 2 {
		t.Fatalf("cells = %v", cells)
	}
	if cells[1].Tasks != 1 || cells[1].Pass != 1 {
		t.Errorf("pass^2 = %+v, want one task at 1", cells[1])
	}
}

// TestBootstrapIntervalIsDeterministicAndBounded: the same data renders the same
// interval, a real rate stays inside [0,1], and the lower bound never exceeds the
// upper one, including the degenerate all-pass case.
func TestBootstrapIntervalIsDeterministicAndBounded(t *testing.T) {
	tasks := []taskSummary{
		{Task: "a", Passes: 2, Reps: 2, Solved: true},
		{Task: "b", Passes: 1, Reps: 2, Solved: false},
		{Task: "c", Passes: 1, Reps: 2, Solved: false},
		{Task: "d", Passes: 0, Reps: 2, Solved: false},
	}
	first, ok := bootstrapInterval(tasks, passRateMetric)
	if !ok {
		t.Fatal("no interval for a four-task set")
	}
	for i := 0; i < 3; i++ {
		again, _ := bootstrapInterval(tasks, passRateMetric)
		if again != first {
			t.Fatalf("interval is not deterministic: %+v then %+v", first, again)
		}
	}
	if first.Low > first.High || first.Low < 0 || first.High > 1 {
		t.Fatalf("interval out of bounds: %+v", first)
	}

	allPass := []taskSummary{
		{Task: "a", Passes: 2, Reps: 2, Solved: true},
		{Task: "b", Passes: 2, Reps: 2, Solved: true},
	}
	iv, ok := bootstrapInterval(allPass, passRateMetric)
	if !ok || iv.Low != 1 || iv.High != 1 {
		t.Fatalf("a set where every attempt passed has interval %+v", iv)
	}
	if _, ok := bootstrapInterval(nil, passRateMetric); ok {
		t.Fatal("an empty set produced an interval")
	}
}

// TestPrintRatePutsTheIntervalBesideTheEstimate is the F6 acceptance: the
// interval is printed next to the rate, not in a footnote the reader has to join.
func TestPrintRatePutsTheIntervalBesideTheEstimate(t *testing.T) {
	tasks := []taskSummary{
		{Task: "a", Passes: 2, Reps: 2},
		{Task: "b", Passes: 1, Reps: 2},
	}
	got := printRate(0.75, tasks, passRateMetric)
	if !strings.Contains(got, "75% [") || !strings.Contains(got, "–") {
		t.Fatalf("printRate = %q, want an interval beside the estimate", got)
	}
}

// TestParetoViewMarksTheFrontierAndTheDominator: a configuration that keeps its
// solve count at twice the tokens is dominated, and the view names by whom.
func TestParetoViewMarksTheFrontierAndTheDominator(t *testing.T) {
	report := baselineReport{Configurations: []configSummary{
		{Name: "cheap", Model: "m", Solved: 10, TaskCount: 18, TotalTokens: 1000, TokensPerSolved: 100},
		{Name: "twice", Model: "m", Solved: 10, TaskCount: 18, TotalTokens: 2000, TokensPerSolved: 200},
		{Name: "better", Model: "m", Solved: 12, TaskCount: 18, TotalTokens: 3000, TokensPerSolved: 250},
	}}
	var b strings.Builder
	printPareto(&b, report)
	out := b.String()
	if !strings.Contains(out, "## Solve versus cost") {
		t.Fatalf("section missing:\n%s", out)
	}
	if !strings.Contains(out, "| `twice` | m | 10/18 | 2000 | 200 | no — dominated by `cheap` |") {
		t.Errorf("the dominated arm is not marked with its dominator:\n%s", out)
	}
	if !strings.Contains(out, "| `cheap` | m | 10/18 | 1000 | 100 | **yes** |") {
		t.Errorf("the frontier arm is not marked:\n%s", out)
	}
	if !strings.Contains(out, "| `better` | m | 12/18 | 3000 | 250 | **yes** |") {
		t.Errorf("more solves at more tokens should stay on the frontier:\n%s", out)
	}
}

// TestModelAndTotalTokensAreDerived: the model column and the cost axis come from
// the recorded attempts, so an older baseline gains both on -render.
func TestModelAndTotalTokensAreDerived(t *testing.T) {
	results := []runResult{
		{Configuration: "build", Model: "deepseek-flash", Tokens: 100},
		{Configuration: "build", Model: "deepseek-flash", Tokens: 200},
		{Configuration: "build", Model: "other", Tokens: 50},
		{Configuration: "build", Model: "deepseek-flash", Tokens: 999, Killed: true},
		{Configuration: "plan", Model: "deepseek-flash", Tokens: 10},
	}
	if got := modelsOf(results, "build"); got != "deepseek-flash, other" {
		t.Errorf("models = %q", got)
	}
	if got := totalTokens(results, "build"); got != 350 {
		t.Errorf("total tokens = %d, want 350 (a killed attempt's count is a prefix)", got)
	}
}

// TestRenderAddsTheModelAxisViews: a baseline written before F6 gains pass^k, the
// model column and the cost view, and the Markdown prints them.
func TestRenderAddsTheModelAxisViews(t *testing.T) {
	dir := t.TempDir()
	older := baselineReport{
		Reps: 2, Runs: 2, Models: map[string]int{"m": 2},
		Configurations: []configSummary{
			{Name: "a", Mode: "build", TaskCount: 1, Solved: 1, Runs: 2, Tasks: []taskSummary{{Task: "t", Reps: 2, Passes: 2, Solved: true}}},
			{Name: "b", Mode: "build", TaskCount: 1, Solved: 0, Runs: 2, Tasks: []taskSummary{{Task: "t", Reps: 2, Passes: 0}}},
		},
		Results: []runResult{
			{Configuration: "a", Task: "t", Rep: 0, Pass: true, Stop: "final", Model: "m", Tokens: 100, Tools: map[string]int{"bash": 1}},
			{Configuration: "a", Task: "t", Rep: 1, Pass: true, Stop: "final", Model: "m", Tokens: 100},
			{Configuration: "b", Task: "t", Rep: 0, Pass: false, Stop: "final", Model: "m", Tokens: 10},
			{Configuration: "b", Task: "t", Rep: 1, Pass: false, Stop: "final", Model: "m", Tokens: 10},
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
	if len(got.Configurations[0].PassCaretK) != 2 || got.Configurations[0].Model != "m" || got.Configurations[0].TotalTokens != 200 {
		t.Fatalf("derived fields not backfilled: %+v", got.Configurations[0])
	}
	markdown, err := os.ReadFile(filepath.Join(dir, "BASELINE.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### pass^k", "## Solve versus cost", "| `a` | m |", "[", "–"} {
		if !strings.Contains(string(markdown), want) {
			t.Errorf("the render does not contain %q:\n%s", want, markdown)
		}
	}
	if !strings.Contains(string(markdown), "Drop from pass^1 to pass^2") {
		t.Errorf("the pass^1 → pass^k drop is not printed:\n%s", markdown)
	}
}
