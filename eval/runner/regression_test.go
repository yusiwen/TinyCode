package main

import (
	"github.com/yusiwen/tinycode/agent"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// reportOf builds a minimal report: one task per (config, task, passes, reps).
func reportOf(corpus string, tasks ...struct {
	config string
	task   string
	passes int
	reps   int
}) baselineReport {
	byConfig := map[string][]taskSummary{}
	for _, tk := range tasks {
		byConfig[tk.config] = append(byConfig[tk.config], taskSummary{
			Task: tk.task, Passes: tk.passes, Reps: tk.reps,
			Solved: tk.passes*2 > tk.reps,
		})
	}
	report := baselineReport{Corpus: corpus, Reps: 2}
	for cfg, list := range byConfig {
		report.Configurations = append(report.Configurations, configSummary{Name: cfg, Tasks: list})
		report.Results = append(report.Results, runResult{Configuration: cfg, Task: list[0].Task})
	}
	sort.Slice(report.Configurations, func(i, j int) bool {
		return report.Configurations[i].Name < report.Configurations[j].Name
	})
	return report
}

type outcomeCase = struct {
	config string
	task   string
	passes int
	reps   int
}

// TestCompareBaselinesOnlyDecidesTheUnambiguousFlips is the pre-registered rule:
// with a handful of repetitions only an exact flip counts either way.
func TestCompareBaselinesOnlyDecidesTheUnambiguousFlips(t *testing.T) {
	baseline := reportOf("d1",
		outcomeCase{"build", "regressed", 2, 2},
		outcomeCase{"build", "improved", 0, 2},
		outcomeCase{"build", "still-solved", 2, 2},
		outcomeCase{"build", "still-broken", 0, 2},
		outcomeCase{"build", "partial", 1, 2},
	)
	current := reportOf("d1",
		outcomeCase{"build", "regressed", 0, 2},
		outcomeCase{"build", "improved", 2, 2},
		outcomeCase{"build", "still-solved", 2, 2},
		outcomeCase{"build", "still-broken", 0, 2},
		outcomeCase{"build", "partial", 0, 2},
	)

	reg := compareBaselines(baseline, current)
	if !reg.Comparable {
		t.Fatalf("not comparable: %s", reg.Note)
	}
	if len(reg.Regressed) != 1 || reg.Regressed[0] != "build/regressed" {
		t.Fatalf("regressed = %v", reg.Regressed)
	}
	if len(reg.Improved) != 1 || reg.Improved[0] != "build/improved" {
		t.Fatalf("improved = %v", reg.Improved)
	}
	// still-solved, still-broken: decided and unchanged. partial: 1/2 → 0/2 is a
	// change the rule declines to call.
	if reg.Unchanged != 2 || reg.Inconclusive != 1 {
		t.Fatalf("unchanged = %d, inconclusive = %d", reg.Unchanged, reg.Inconclusive)
	}
}

// TestCompareBaselinesRefusesADifferentCorpus: a per-task comparison against a
// corpus that changed is meaningless, and the report says so instead of guessing.
func TestCompareBaselinesRefusesADifferentCorpus(t *testing.T) {
	baseline := reportOf("aaaa", outcomeCase{"build", "a", 2, 2})
	current := reportOf("bbbb", outcomeCase{"build", "a", 0, 2})
	reg := compareBaselines(baseline, current)
	if reg.Comparable {
		t.Fatal("compared two different corpora")
	}
	if !strings.Contains(reg.Note, "corpus changed") {
		t.Fatalf("note = %q", reg.Note)
	}
	if len(reg.Regressed) != 0 {
		t.Fatalf("regressed = %v", reg.Regressed)
	}
}

// TestCompareBaselinesRefusesAFileWithNoAttempts: an empty stored report is not a
// zero baseline, it is a missing one.
func TestCompareBaselinesRefusesAFileWithNoAttempts(t *testing.T) {
	reg := compareBaselines(baselineReport{}, reportOf("d1", outcomeCase{"build", "a", 2, 2}))
	if reg.Comparable {
		t.Fatal("compared against an empty baseline")
	}
}

// TestCorpusDigestTracksTheTaskSpecs: the digest is what makes "same corpus" a
// fact rather than an assumption.
func TestCorpusDigestTracksTheTaskSpecs(t *testing.T) {
	dir := t.TempDir()
	write := func(task, body string) {
		path := filepath.Join(dir, task)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "TASK"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "base: 1\nfix: 2\n")
	write("b", "base: 3\nfix: 4\n")
	first, err := corpusDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := corpusDigest(dir)
	if first != again {
		t.Fatalf("not stable: %s vs %s", first, again)
	}

	// A changed commit is a changed corpus.
	write("b", "base: 3\nfix: 5\n")
	second, _ := corpusDigest(dir)
	if first == second {
		t.Fatal("the digest ignored a changed TASK")
	}

	// The order tasks are listed in does not matter.
	third := t.TempDir()
	for _, name := range []string{"b", "a"} {
		data, _ := os.ReadFile(filepath.Join(dir, name, "TASK"))
		path := filepath.Join(third, name)
		os.MkdirAll(path, 0o755)
		os.WriteFile(filepath.Join(path, "TASK"), data, 0o644)
	}
	fourth, _ := corpusDigest(third)
	if fourth != second {
		t.Fatalf("the digest depends on directory order: %s vs %s", fourth, second)
	}
}

// TestRegressionSectionIsRendered: the section is what a release decision reads.
func TestRegressionSectionIsRendered(t *testing.T) {
	report := reportOf("d1", outcomeCase{"build", "a", 0, 2})
	reg := compareBaselines(reportOf("d1", outcomeCase{"build", "a", 2, 2}), report)
	report.Regression = &reg
	var out strings.Builder
	printMarkdown(&out, report)
	if !strings.Contains(out.String(), "## Regression against the baseline") {
		t.Fatalf("the section is missing:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Regressed (1):** build/a") {
		t.Fatalf("the regression is not named:\n%s", out.String())
	}
}

// TestCompareBaselinesRefusesADifferentBudget: `limited` is defined by its token
// budget, so a baseline made with another one measured a different experiment. The
// first paid run after F4 landed reported six "regressions" that were exactly this.
func TestCompareBaselinesRefusesADifferentBudget(t *testing.T) {
	baseline := reportOf("", outcomeCase{"limited", "a", 2, 2})
	baseline.Knobs.LimitedBudget = 12000
	current := reportOf("", outcomeCase{"limited", "a", 0, 2})
	current.Knobs.LimitedBudget = 4000

	reg := compareBaselines(baseline, current)
	if reg.Comparable {
		t.Fatal("compared two different budgets")
	}
	if !strings.Contains(reg.Note, "limited budget changed") {
		t.Fatalf("note = %q", reg.Note)
	}
	if len(reg.Regressed) != 0 {
		t.Fatalf("a budget difference was reported as regressions: %v", reg.Regressed)
	}
}

// TestAnUnrecordedBudgetExcludesOnlyTheLimitedRows: a baseline written before the
// knobs were recorded cannot speak for `limited`, but its build rows are still a
// fair comparison.
func TestAnUnrecordedBudgetExcludesOnlyTheLimitedRows(t *testing.T) {
	baseline := reportOf("", // no knobs recorded: an older baseline file
		outcomeCase{"build", "a", 2, 2},
		outcomeCase{"limited", "a", 2, 2},
	)
	current := reportOf("",
		outcomeCase{"build", "a", 0, 2},
		outcomeCase{"limited", "a", 0, 2},
	)
	current.Knobs.LimitedBudget = 4000

	reg := compareBaselines(baseline, current)
	if !reg.Comparable {
		t.Fatalf("the build rows are comparable: %s", reg.Note)
	}
	if !strings.Contains(reg.Note, "does not record -limited-budget") {
		t.Fatalf("the note does not explain the excluded rows: %q", reg.Note)
	}
	if len(reg.Regressed) != 1 || reg.Regressed[0] != "build/a" {
		t.Fatalf("regressed = %v, want only build/a", reg.Regressed)
	}
	if reg.Inconclusive != 1 {
		t.Fatalf("inconclusive = %d, want the excluded limited row", reg.Inconclusive)
	}
}

// TestCompareBaselinesRefusesADifferentStepBudget: 50 steps and 300 steps are two
// experiments (roadmap F5), so a recorded difference refuses the comparison.
func TestCompareBaselinesRefusesADifferentStepBudget(t *testing.T) {
	baseline := reportOf("", outcomeCase{"build", "a", 2, 2})
	baseline.Knobs.MaxSteps = map[string]int{"build": 50}
	current := reportOf("", outcomeCase{"build", "a", 0, 2})
	current.Knobs.MaxSteps = map[string]int{"build": 300}

	reg := compareBaselines(baseline, current)
	if reg.Comparable {
		t.Fatal("compared two different step budgets")
	}
	if !strings.Contains(reg.Note, "step budget changed") || !strings.Contains(reg.Note, "build") {
		t.Fatalf("note = %q", reg.Note)
	}
	if len(reg.Regressed) != 0 {
		t.Fatalf("a step-budget difference was reported as regressions: %v", reg.Regressed)
	}
}

// TestAnUnrecordedStepBudgetIsNotedAndCompared: a baseline written before F5
// cannot say what budget it ran with. It still compares, with the uncertainty
// named, rather than refusing every old baseline.
func TestAnUnrecordedStepBudgetIsNotedAndCompared(t *testing.T) {
	baseline := reportOf("", outcomeCase{"build", "a", 2, 2}) // no knobs: an older baseline
	current := reportOf("", outcomeCase{"build", "a", 0, 2})
	current.Knobs.MaxSteps = map[string]int{"build": 50}

	reg := compareBaselines(baseline, current)
	if !reg.Comparable {
		t.Fatalf("refused a baseline only because the record predates the field: %s", reg.Note)
	}
	if !strings.Contains(reg.Note, "does not record the step budget") {
		t.Fatalf("note = %q", reg.Note)
	}
	if len(reg.Regressed) != 1 || reg.Regressed[0] != "build/a" {
		t.Fatalf("regressed = %v", reg.Regressed)
	}
}

// TestStepBudgetsResolveDefaultsAndOverrides: the knobs block records what each
// configuration actually ran with — the agent's built-in default or the variant's
// explicit value.
func TestStepBudgetsResolveDefaultsAndOverrides(t *testing.T) {
	budgets := stepBudgets([]configuration{
		{Name: "build", Mode: "build"},
		{Name: "plan", Mode: "plan"},
		{Name: "steps150", Mode: "build", MaxSteps: 150},
	})
	if budgets["steps150"] != 150 {
		t.Errorf("explicit override = %d, want 150", budgets["steps150"])
	}
	wantBuild := agent.DefaultAgents()["build"].MaxSteps
	if budgets["build"] != wantBuild {
		t.Errorf("build default = %d, want the agent default %d", budgets["build"], wantBuild)
	}
	if budgets["plan"] != agent.DefaultAgents()["plan"].MaxSteps {
		t.Errorf("plan default = %d", budgets["plan"])
	}
}

// TestModuleCorpusDigestTracksTheTaskSet: roadmap F6 fixes the task list, so the
// module corpus is fingerprinted too — a report says which task set it measured,
// and editing or adding a task makes two reports incomparable, the way it
// already did for repository tasks.
func TestModuleCorpusDigestTracksTheTaskSet(t *testing.T) {
	dir := t.TempDir()
	writeTask := func(name, prompt string) {
		t.Helper()
		taskDir := filepath.Join(dir, name)
		if err := os.MkdirAll(taskDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(taskDir, "PROMPT"), []byte(prompt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTask("a", "make it pass")
	writeTask("b", "fix the bug")

	first, err := moduleCorpusDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := moduleCorpusDigest(dir)
	if err != nil || again != first {
		t.Fatalf("digest is not stable: %q then %q (%v)", first, again, err)
	}
	if len(first) != 64 {
		t.Errorf("digest = %q, want a sha256 hex", first)
	}

	writeTask("a", "make it pass, with a cap")
	edited, err := moduleCorpusDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if edited == first {
		t.Error("editing a task's prompt did not change the corpus digest")
	}

	writeTask("c", "a new task")
	added, err := moduleCorpusDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if added == edited {
		t.Error("adding a task did not change the corpus digest")
	}

	// A corpus whose digest changed is refused by the comparison, the same rule
	// the repository-task digest already enforces.
	baseline := reportOf("first", outcomeCase{"build", "a", 2, 2})
	baseline.Corpus = first
	current := reportOf("second", outcomeCase{"build", "a", 0, 2})
	current.Corpus = added
	if reg := compareBaselines(baseline, current); reg.Comparable {
		t.Fatal("compared two different module corpora")
	}
}

// TestCorpusForRunPicksTheTaskSet: the module tasks when no -repo-tasks is given,
// the repository tasks with it, and nothing for a hidden-test spike.
func TestCorpusForRunPicksTheTaskSet(t *testing.T) {
	module := t.TempDir()
	if err := os.MkdirAll(filepath.Join(module, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(module, "a", "PROMPT"), []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	repos := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repos, "rt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repos, "rt", "TASK"), []byte("repo task"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := corpusForRun("", module, ""); got == "" {
		t.Error("module corpus has no fingerprint")
	}
	if got := corpusForRun(repos, module, ""); got == "" {
		t.Error("repository corpus has no fingerprint")
	}
	if got := corpusForRun("", module, "hidden"); got != "" {
		t.Errorf("a hidden spike got a fingerprint: %q", got)
	}
}
