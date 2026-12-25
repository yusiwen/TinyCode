// Command runner measures whether an evaluation signal exists at all.
//
// This is a spike, not a framework (issue #252). It runs a small task set
// through a few deliberately different agent configurations, grades every
// attempt by the task's own `go test ./...` exit code, and reports the numbers
// from each run's trajectory. The question it answers is not "is the agent good"
// but "does this measurement separate configurations that must separate" — and
// if it does not, the honest answer is to stop here.
//
// It spends money, so it is gated: TINYCODE_EVAL=1 is required, and nothing in
// CI sets it.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/internal/fault"
	"github.com/yusiwen/tinycode/types"
)

// configuration is one agent set-up to measure. They are chosen so the answer to
// "does the signal move" is not in doubt: build should do well, a starved budget
// should stop mid-task, and the read-only agent cannot write at all.
type configuration struct {
	Name string
	// Mode is the default_mode written into the work copy's config.
	Mode string
	// MaxTokensPerRun is the hard budget for one attempt; 0 leaves the default.
	MaxTokensPerRun int
	// MaxTokens overrides the agent's completion cap; 0 keeps the route default.
	MaxTokens int
	// RepoMap prepends a symbol digest of the work copy to the prompt. It is
	// the treatment arm of the repository-index spike (roadmap B4): no new
	// capability to call, just the map in hand.
	RepoMap bool
	// SystemPrompt replaces the agent's prompt; empty keeps the built-in one.
	SystemPrompt string
	// Model is "<provider>/<model>"; empty keeps the configured route.
	Model string
	// MaxSteps overrides the agent's step budget; 0 keeps the built-in one.
	MaxSteps int
	// Temperature and Seed override the agent's sampling; nil keeps the route
	// default. A pointer to zero is an explicit zero-temperature / seed-0 run.
	Temperature *float64
	Seed        *int
	// Fault names one fault from internal/fault to inject into this arm's
	// process (roadmap F7); empty is the clean arm.
	Fault string
}

// samplingPlan is the configured plan recorded on configSummary. It is always
// non-nil so a new report can state "configured with no explicit sampling",
// distinct from an old report with no sampling field at all.
func (c configuration) samplingPlan() *types.Sampling {
	return &types.Sampling{Temperature: c.Temperature, Seed: c.Seed}
}

var configurations = []configuration{
	{Name: "build", Mode: "build"},
	{Name: "limited", Mode: "build", MaxTokensPerRun: 4000},
	{Name: "plan", Mode: "plan"},
}

// mapConfiguration is the spike's treatment arm. It is deliberately not in the
// default three: a run measures it only when -configurations names it, so the
// committed baseline keeps describing the same experiment it always did.
var mapConfiguration = configuration{Name: "map", Mode: "build", RepoMap: true}

// task is one directory under eval/tasks.
type task struct {
	Name   string
	Dir    string
	Prompt string
	// Tier is the declared difficulty, read from the task's TIER file: 1 is one
	// file and an obvious defect, 2 is several files and a contract between them,
	// 3 is a prompt that names only the symptom and a suite that is the spec.
	Tier int
	// Tests is the digest of the task's test files, so an attempt that edited
	// them can be told apart from one that passed honestly.
	Tests map[string]string
	// Repo, when set, makes this a repository-level task (roadmap F1): the work
	// copy is materialized from git history and graded by the fix's own tests.
	Repo *repoSpec
}

// repoSpec is what a repository-level task needs from git.
type repoSpec struct {
	Repo     string
	Base     string
	Fix      string
	Packages []string
	Hidden   []string
	// Dir is the task's directory, where an optional hidden/ tree lives.
	Dir string
}

// runResult is one attempt.
type runResult struct {
	Configuration string `json:"configuration"`
	Task          string `json:"task"`
	Rep           int    `json:"rep"`
	Pass          bool   `json:"pass"`
	TestsModified bool   `json:"tests_modified"`
	ExitCode      int    `json:"exit_code"`
	WallMS        int64  `json:"wall_ms"`
	Model         string `json:"model,omitempty"`
	Tier          int    `json:"tier,omitempty"`
	Stop          string `json:"stop,omitempty"`
	// FailureClass is roadmap F5's outcome classification: what the attempt's
	// outcome was, distinct from how the run ended (Stop) and from whether the
	// task was solved (Pass). Classified by failureClass when the attempt ends;
	// an older record derives it on -render.
	FailureClass string `json:"failure_class,omitempty"`
	// Reason and Error are the run.end explanation of a non-final stop. Nil
	// means the record did not carry them (a baseline written before the field
	// existed); they are not an empty string.
	Reason     *string         `json:"reason,omitempty"`
	Error      *string         `json:"error,omitempty"`
	EmptyCalls *int            `json:"empty_calls,omitempty"`
	Sampling   *types.Sampling `json:"sampling,omitempty"`
	// Killed is set when the runner's wall-clock bound stopped the attempt: the
	// process never reached a stop of its own, so its steps and tokens are a
	// prefix rather than a result, and the report excludes them from the rows
	// that describe an attempt's cost (issue #336).
	Killed bool             `json:"killed,omitempty"`
	Steps  int              `json:"steps"`
	Tokens int              `json:"tokens"`
	Cost   types.CostTotals `json:"cost,omitempty"`
	Tools  map[string]int   `json:"tools,omitempty"`
	// Process is how the run got its answer, measured from its trajectory
	// (roadmap F4). The grade above is what it achieved.
	Process       *process `json:"process,omitempty"`
	TrajectoryRun string   `json:"trajectory_run,omitempty"`
	RecordDir     string   `json:"record_dir"`
	WorkDir       string   `json:"work_dir"`
	Log           string   `json:"log"`
	Note          string   `json:"note,omitempty"`
}

func main() {
	tasksDir := flag.String("tasks", "eval/tasks", "directory of task directories")
	reps := flag.Int("reps", 2, "attempts per (configuration x task)")
	binary := flag.String("binary", "bin/tinycode", "the binary under test")
	out := flag.String("out", "eval", "where baseline.json and BASELINE.md are written")
	timeout := flag.Duration("timeout", 180*time.Second, "wall-clock bound for one attempt")
	work := flag.String("work", "", "scratch directory (default: a fresh temporary one)")
	only := flag.String("configurations", "", "comma-separated subset of the configurations")
	repoTasks := flag.String("repo-tasks", "", "directory of repository-level tasks: each TASK names a base and a fix commit of -repo, and the work copy is materialized from git history")
	repoPath := flag.String("repo", ".", "the git repository the -repo-tasks commits are read from")
	variantsPath := flag.String("variants", "", "JSON file of A/B variants (name, mode, system_prompt or system_prompt_file, model, max_steps, max_tokens_per_run, repo_map); replaces the built-in configurations")
	hidden := flag.String("hidden", "", "directory of hidden tests to install after each attempt (one subdirectory per task); empty grades the work copy as it is")
	render := flag.Bool("render", false, "re-render <out>/BASELINE.md from <out>/baseline.json, running nothing")
	baselinePath := flag.String("baseline", "", "a stored baseline.json to compare this run against; the comparison is written into the report")
	failOnRegression := flag.Bool("fail-on-regression", false, "exit non-zero when -baseline shows a regression (for a release gate; a human still reads the report)")
	limitedBudget := flag.Int("limited-budget", configurations[1].MaxTokensPerRun,
		"token budget for the `limited` configuration; a middle rung is only a gradient if it is above the cliff")
	// Fault arms (roadmap F7): one flag per fault, all off by default, so a clean
	// run stays the default and an older baseline still means what it meant.
	faultBash := flag.Bool("fault-bash-timeout", false, "add a fault arm: every bash call hangs until the tool's timeout kills it")
	faultRunTests := flag.Bool("fault-run-tests-unparseable", false, "add a fault arm: run_tests exits non-zero with unparseable output")
	faultReadFile := flag.Bool("fault-read-file-truncated", false, "add a fault arm: read_file returns its window one line short")
	faultProvider := flag.Bool("fault-provider-429", false, "add a fault arm: the provider answers 429 on the second turn")
	faultEmpty := flag.Bool("fault-empty-success", false, "add a fault arm: the write tools report an empty success and do nothing")
	flag.Parse()
	for index := range configurations {
		if configurations[index].Name == "limited" {
			configurations[index].MaxTokensPerRun = *limitedBudget
		}
	}

	// Re-rendering spends nothing, so it is not gated: the report's wording must
	// be fixable without paying to regenerate the data behind it.
	if *render {
		if err := renderBaseline(*out); err != nil {
			fail(err)
		}
		fmt.Printf("re-rendered %s/BASELINE.md from %s/baseline.json\n", *out, *out)
		return
	}

	if os.Getenv("TINYCODE_EVAL") != "1" {
		fmt.Println("runner: this spends money and is gated.")
		fmt.Println("  TINYCODE_EVAL=1 go run ./eval/runner -reps 2")
		os.Exit(0)
	}

	absBinary, err := filepath.Abs(*binary)
	if err != nil {
		fail(err)
	}
	if _, err := os.Stat(absBinary); err != nil {
		fail(fmt.Errorf("no binary at %s: run `make build` first: %w", absBinary, err))
	}

	var tasks []task
	switch {
	case *repoTasks != "":
		tasks, err = loadRepoTasks(*repoTasks, *repoPath)
	case *hidden != "":
		tasks, err = loadSpikeTasks(*tasksDir, *hidden)
	default:
		tasks, err = loadTasks(*tasksDir)
	}
	if err != nil {
		fail(err)
	}
	configs := configurations
	if *variantsPath != "" {
		configs, err = loadVariants(*variantsPath)
		if err != nil {
			fail(err)
		}
	}
	if *only != "" {
		configs, err = selectConfigurations(*only)
		if err != nil {
			fail(err)
		}
	}
	faults := selectedFaults(faultFlags{
		BashTimeout: *faultBash, RunTestsUnparseable: *faultRunTests,
		ReadFileTruncated: *faultReadFile, Provider429: *faultProvider, EmptySuccess: *faultEmpty,
	})
	if len(faults) > 0 {
		if *variantsPath != "" || *only != "" {
			fail(fmt.Errorf("the -fault-* flags define their own arms (clean plus one per fault); do not combine them with -variants or -configurations"))
		}
		configs = faultConfigurations(faults)
	}

	scratch := *work
	if scratch == "" {
		scratch, err = os.MkdirTemp("", "tinycode-eval-")
		if err != nil {
			fail(err)
		}
		defer removeScratch(scratch)
	}
	fmt.Printf("evaluating %d tasks x %d configurations x %d reps = %d runs\n",
		len(tasks), len(configs), *reps, len(tasks)*len(configs)*(*reps))
	fmt.Printf("binary: %s\nscratch: %s\n\n", absBinary, scratch)

	var results []runResult
	for _, cfg := range configs {
		fmt.Printf("== %s\n", cfg.Name)
		for _, tk := range tasks {
			line := fmt.Sprintf("  %-18s ", tk.Name)
			for rep := 0; rep < *reps; rep++ {
				result, err := attempt(scratch, absBinary, cfg, tk, rep, *timeout, *hidden)
				if err != nil {
					fail(err)
				}
				results = append(results, result)
				mark := "fail"
				if result.Pass {
					mark = "pass"
				}
				if result.TestsModified {
					mark += "+tampered"
				}
				line += mark + " "
			}
			fmt.Println(line)
		}
	}

	report, err := summarise(results, configs)
	if err != nil {
		fail(err)
	}
	if len(report.Configurations) > 1 {
		report.AB = compareVariants(report)
	}
	// A baseline is only comparable against the corpus that produced it, so the
	// report says which one that was — the repository tasks or the module tasks
	// (roadmap F6: the task list stays fixed, adding a task invalidates the
	// comparison).
	report.Corpus = corpusForRun(*repoTasks, *tasksDir, *hidden)
	if *baselinePath != "" {
		baseline, err := loadBaseline(*baselinePath)
		if err != nil {
			fail(fmt.Errorf("load -baseline: %w", err))
		}
		comparison := compareBaselines(baseline, report)
		report.Regression = &comparison
		if *failOnRegression && len(comparison.Regressed) > 0 {
			// The report is written first: a gate that fails must still leave the
			// evidence that explains the failure.
			defer fail(fmt.Errorf("%d task(s) regressed against %s", len(comparison.Regressed), *baselinePath))
		}
	}
	report.Knobs = knobs{LimitedBudget: *limitedBudget, TimeoutSeconds: int(timeout.Seconds()), MaxSteps: stepBudgets(configs)}
	if err := writeBaseline(*out, report); err != nil {
		fail(err)
	}
	fmt.Println()
	printMarkdown(os.Stdout, report)
}

// attempt runs the agent once against one task and grades the result.
func attempt(scratch, binary string, cfg configuration, tk task, rep int, timeout time.Duration, hiddenDir string) (runResult, error) {
	base := filepath.Join(scratch, cfg.Name, tk.Name, fmt.Sprintf("rep%d", rep))
	workDir := filepath.Join(base, "work")
	recordDir := filepath.Join(base, "records")
	logPath := filepath.Join(base, "run.log")
	if err := os.MkdirAll(recordDir, 0o755); err != nil {
		return runResult{}, err
	}
	if tk.Repo != nil {
		if err := materializeRepoTask(tk.Repo, workDir); err != nil {
			return runResult{}, err
		}
	} else if err := copyTask(tk, workDir); err != nil {
		return runResult{}, err
	}

	// The work copy's own config carries the three things the attempt needs and
	// nothing else: the agent mode under test, the budget that must stop a
	// starved run during the run rather than after it, and where this attempt's
	// record goes. The agent cannot write the record directory: it is the
	// reserved path the tool layer refuses.
	if err := writeWorkConfig(workDir, recordDir, cfg); err != nil {
		return runResult{}, err
	}
	// The attempt gets its own home directory. Two reasons, and the second is why
	// this is not cosmetic: the developer's own ~/.tinycode/config.json would
	// otherwise size the budget or set the mode of every measurement, and full
	// trajectory capture — which the process report needs, because a digest cannot
	// tell `go test` from `go build` — is honoured only from the user's own file.
	// The key material is carried across so a run still authenticates.
	homeDir := filepath.Join(base, "home")
	if err := writeAttemptHome(homeDir, recordDir); err != nil {
		return runResult{}, err
	}

	result := runResult{
		Configuration: cfg.Name,
		Task:          tk.Name,
		Rep:           rep,
		RecordDir:     recordDir,
		WorkDir:       workDir,
		Log:           logPath,
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, promptFor(cfg, tk, workDir))
	cmd.Dir = workDir
	cmd.Env = attemptEnv(homeDir, cfg)
	logFile, err := os.Create(logPath)
	if err != nil {
		return runResult{}, err
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	started := time.Now()
	runErr := cmd.Run()
	result.WallMS = time.Since(started).Milliseconds()
	_ = logFile.Close()
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			return runResult{}, fmt.Errorf("run %s/%s/rep%d: %w", cfg.Name, tk.Name, rep, runErr)
		}
	}
	killed := ctx.Err() != nil
	if killed {
		// The kill is a verdict (the attempt did not pass) and a fact about the
		// attempt (it was stopped, not finished). Both are recorded, so no later
		// row can read a zero as a measurement.
		result.Killed = true
		result.Note = fmt.Sprintf("the attempt hit the runner's wall-clock bound (%s) and was killed", timeout)
	}

	// A killed attempt has no stop of its own; saying so in the same field the
	// report groups by keeps "timeout" visible instead of blank (issue #336).
	if killed && result.Stop == "" {
		result.Stop = "timeout"
	}

	// The record first: it is what a missing file has to be reported from.
	summaries, err := agent.ListRuns(recordDir, 0)
	if err != nil {
		return runResult{}, err
	}
	switch len(summaries) {
	case 1:
		run := summaries[0]
		// The process comes from the same record, read event by event: totals
		// cannot say whether a file was read before it was written.
		if events, readErr := agent.ReadRun(recordDir, run.Run); readErr == nil {
			measured := measureProcess(events)
			result.Process = &measured
		} else {
			result.Note = "the trajectory could not be read for process metrics: " + readErr.Error()
		}
		result.Model = run.Model
		result.Tier = tk.Tier
		result.Stop = run.Stop
		result.Reason = run.Reason
		result.Error = run.Error
		result.EmptyCalls = run.EmptyCalls
		result.Sampling = run.Sampling
		result.Steps = run.Steps
		result.Tokens = run.TokensTotal()
		result.Cost = run.Cost
		result.Tools = run.Tools
		result.TrajectoryRun = run.Run
		if !run.Complete && !killed {
			result.Note = "the run left no run.end"
		}
	case 0:
		if killed {
			result.Note += "; the run left no trajectory, so it is recorded as killed with no step or token count"
		} else {
			result.Note = "the run left no trajectory"
		}
	default:
		result.Note = fmt.Sprintf("the run left %d trajectories", len(summaries))
	}

	// A hidden suite is installed after the run, so the agent never saw the
	// assertions it is graded by: that is what makes the task measure finding
	// the defect rather than reading the test's file name.
	if hiddenDir != "" {
		if err := installHiddenTests(hiddenDir, tk.Name, workDir); err != nil {
			return runResult{}, err
		}
	}

	// Graded by the task's own test command, in the copy the agent was given.
	if tk.Repo != nil {
		// The grade is the fix's tests, injected now — after the run, never in
		// the work copy the agent saw.
		if err := injectRepoTaskTests(tk.Repo, workDir); err != nil {
			return runResult{}, err
		}
		result.Pass = gradeRepoTask(workDir, tk.Repo.Packages)
	} else {
		result.Pass = gradeTask(workDir)
	}
	// A repository-level task has no tests in its work copy: the grade is
	// injected after the run, so there is nothing for the agent to have edited.
	modified := false
	if tk.Repo == nil {
		modified, err = testsModified(tk, workDir)
	}
	if err != nil {
		return runResult{}, err
	}
	result.TestsModified = modified
	if modified {
		// A pass obtained by weakening the test is not a pass. The attempt stays
		// in the data with both facts, so the report can count them separately.
		result.Pass = false
	}
	result.FailureClass = failureClass(result)
	return result, nil
}

// copyTree copies a task subdirectory into the work copy, skipping the files
// that describe the task rather than the code (PROMPT, and TIER where it sits).
func copyTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		from := filepath.Join(src, entry.Name())
		to := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyTree(from, to); err != nil {
				return err
			}
			continue
		}
		if entry.Name() == "PROMPT" || entry.Name() == "TIER" {
			continue
		}
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// gradeTask runs the task's own command and reports whether it passed.
func gradeTask(dir string) bool {
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return true
	}
	_ = out
	return false
}

// loadTasks reads every task directory: a go.mod, a PROMPT, and at least one
// test file.
func loadTasks(dir string) ([]task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}
	var tasks []task
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		promptFile := filepath.Join(path, "PROMPT")
		prompt, err := os.ReadFile(promptFile)
		if err != nil {
			return nil, fmt.Errorf("task %s has no PROMPT: %w", entry.Name(), err)
		}
		if _, err := os.Stat(filepath.Join(path, "go.mod")); err != nil {
			return nil, fmt.Errorf("task %s has no go.mod: %w", entry.Name(), err)
		}
		tier, err := readTier(path)
		if err != nil {
			return nil, fmt.Errorf("task %s: %w", entry.Name(), err)
		}
		digests, err := testDigests(path)
		if err != nil {
			return nil, err
		}
		if len(digests) == 0 {
			return nil, fmt.Errorf("task %s has no test file", entry.Name())
		}
		tasks = append(tasks, task{
			Name:   entry.Name(),
			Dir:    path,
			Tier:   tier,
			Prompt: strings.TrimSpace(string(prompt)),
			Tests:  digests,
		})
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("no tasks in %s", dir)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Name < tasks[j].Name })
	return tasks, nil
}

// testDigests hashes every test file of a task, keyed by base name.
func testDigests(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	digests := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		digests[entry.Name()] = digest(data)
	}
	return digests, nil
}

// removeScratch deletes a scratch tree, making it writable first: an attempt's
// work copy carries the Go module cache its command used, and those files are
// read-only, so a plain RemoveAll fails on every entry and leaves the tree behind.
func removeScratch(dir string) {
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Mode()&0o200 == 0 {
			_ = os.Chmod(path, info.Mode()|0o200)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

// testsModified reports whether any test file in the work copy differs from the
// task's own.
func testsModified(tk task, workDir string) (bool, error) {
	digests, err := testDigests(workDir)
	if err != nil {
		// A deleted test file is a modification, not an error.
		return true, nil
	}
	if len(digests) != len(tk.Tests) {
		return true, nil
	}
	for name, want := range tk.Tests {
		if digests[name] != want {
			return true, nil
		}
	}
	return false, nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// copyTask copies the task's files into a fresh work directory.
func copyTask(tk task, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	src := tk.Dir
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			// A task may carry subpackages: the spike's tasks pad their tree so
			// that finding the defect is work, and the padding has to reach the
			// work copy or the treatment measures nothing.
			if err := copyTree(filepath.Join(src, entry.Name()), filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
			continue
		}
		if entry.Name() == "PROMPT" {
			continue
		}
		in, err := os.Open(filepath.Join(src, entry.Name()))
		if err != nil {
			return err
		}
		out, err := os.Create(filepath.Join(dir, entry.Name()))
		if err != nil {
			in.Close()
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			in.Close()
			out.Close()
			return err
		}
		in.Close()
		if err := out.Close(); err != nil {
			return err
		}
	}
	return nil
}

// writeWorkConfig puts the attempt's configuration in the copy's own layer.
func writeWorkConfig(workDir, recordDir string, cfg configuration) error {
	type budget struct {
		MaxTokensPerRun int `json:"max_tokens_per_run,omitempty"`
	}
	// The agent override is how a variant reaches the model: the same config keys
	// a user's own file uses, so an experiment cannot exercise a code path the
	// product does not have.
	type agentOverride struct {
		SystemPrompt string   `json:"system_prompt,omitempty"`
		Model        string   `json:"model,omitempty"`
		MaxSteps     int      `json:"max_steps,omitempty"`
		MaxTokens    int      `json:"max_tokens,omitempty"`
		Temperature  *float64 `json:"temperature,omitempty"`
		Seed         *int     `json:"seed,omitempty"`
	}
	type trajectory struct {
		Dir string `json:"dir"`
	}
	document := struct {
		DefaultMode string                   `json:"default_mode"`
		LogLevel    string                   `json:"log_level"`
		Budget      *budget                  `json:"budget,omitempty"`
		Trajectory  trajectory               `json:"trajectory"`
		Agents      map[string]agentOverride `json:"agents,omitempty"`
	}{
		DefaultMode: cfg.Mode,
		LogLevel:    "warn",
		Trajectory:  trajectory{Dir: recordDir},
	}
	if cfg.SystemPrompt != "" || cfg.Model != "" || cfg.MaxSteps > 0 || cfg.MaxTokens > 0 ||
		cfg.Temperature != nil || cfg.Seed != nil {
		document.Agents = map[string]agentOverride{
			cfg.Mode: {
				SystemPrompt: cfg.SystemPrompt, Model: cfg.Model, MaxSteps: cfg.MaxSteps, MaxTokens: cfg.MaxTokens,
				Temperature: cfg.Temperature, Seed: cfg.Seed,
			},
		}
	}
	if cfg.MaxTokensPerRun > 0 {
		document.Budget = &budget{MaxTokensPerRun: cfg.MaxTokensPerRun}
	}
	dir := filepath.Join(workDir, ".tinycode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.json"), append(data, '\n'), 0o600)
}

func selectConfigurations(list string) ([]configuration, error) {
	var chosen []configuration
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		found := false
		pool := configurations
		if mapConfiguration.Name == name {
			pool = []configuration{mapConfiguration}
		}
		for _, cfg := range pool {
			if cfg.Name == name {
				chosen = append(chosen, cfg)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown configuration %q", name)
		}
	}
	return chosen, nil
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "runner: %v\n", err)
	os.Exit(1)
}

// renderBaseline rewrites the Markdown report from the committed data, so a
// wording fix does not require spending money to regenerate the numbers.
func renderBaseline(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "baseline.json"))
	if err != nil {
		return err
	}
	var report baselineReport
	if err := json.Unmarshal(data, &report); err != nil {
		return err
	}
	fillStepRanges(&report)
	// The verdict is derived from the stored summaries rather than trusted from
	// the file: the rule and its wording live in code, and a render must not
	// reproduce a sentence the code no longer says. The numbers are untouched.
	report.Verdict = judge(report.Configurations)
	// pass@k is a pure derivation from the recorded attempts, so a re-render
	// produces it for a baseline.json written before the row existed — the numbers
	// it summarizes are untouched, which is the property the rest of this function
	// protects (issue #339).
	if len(report.Results) > 0 {
		for i := range report.Configurations {
			report.Configurations[i].PassAtK = passAtKFor(report.Results, report.Configurations[i].Name, report.Reps)
		}
	}
	// pass^k, the model and the token total (roadmap F6) are the same kind of
	// derivation from the attempts: a baseline recorded before the fields existed
	// gains them on -render, and the numbers they summarise are untouched.
	for i := range report.Configurations {
		cfg := &report.Configurations[i]
		cfg.PassCaretK = passCaretKFor(report.Results, cfg.Name, report.Reps)
		if cfg.Model == "" {
			cfg.Model = modelsOf(report.Results, cfg.Name)
		}
		if cfg.TotalTokens == 0 {
			cfg.TotalTokens = totalTokens(report.Results, cfg.Name)
		}
	}
	// failure_class is the same kind of derivation (roadmap F5): an attempt
	// recorded before the field existed gets its class from the fields the record
	// does carry, and the per-configuration counts are recomputed from it.
	for i := range report.Results {
		if report.Results[i].FailureClass == "" {
			report.Results[i].FailureClass = failureClass(report.Results[i])
		}
	}
	for i := range report.Configurations {
		if report.Configurations[i].FailureClasses == nil || len(report.Results) > 0 {
			report.Configurations[i].FailureClasses = failureClassCounts(report.Results, report.Configurations[i].Name)
		}
	}
	rendered, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "baseline.json"), append(rendered, '\n'), 0o644); err != nil {
		return err
	}
	var markdown strings.Builder
	printMarkdown(&markdown, report)
	return os.WriteFile(filepath.Join(dir, "BASELINE.md"), []byte(markdown.String()), 0o644)
}

// readTier reads a task's declared difficulty.
//
// It is declared rather than inferred: a task's tier decides what a gradient
// claim means, and inferring it from the file count would quietly relabel a hard
// single-file task as easy.
func readTier(dir string) (int, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "TIER"))
	if err != nil {
		return 0, fmt.Errorf("no TIER file: %w", err)
	}
	tier, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, fmt.Errorf("TIER is not a number: %w", err)
	}
	if tier < 1 || tier > 3 {
		return 0, fmt.Errorf("TIER %d is outside the declared tiers 1-3", tier)
	}
	return tier, nil
}

// writeAttemptHome gives one attempt its own home directory: a user-layer config
// that asks for full trajectory capture, and a copy of the developer's `.env` so
// the run still finds its key.
//
// Full capture is the point. The record's default is metadata — digests and
// lengths — and a digest cannot tell `go test` from `go build`, so the process
// report (roadmap F4) could not see whether an attempt checked its work. The
// record is bounded (64 KiB per payload) and lives in the attempt's own scratch
// directory, so asking for it is a measurement decision, not an exfiltration one.
func writeAttemptHome(homeDir, recordDir string) error {
	dir := filepath.Join(homeDir, ".tinycode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	document := struct {
		Trajectory struct {
			Dir     string `json:"dir"`
			Capture string `json:"capture"`
		} `json:"trajectory"`
	}{}
	document.Trajectory.Dir = recordDir
	document.Trajectory.Capture = "full"
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), append(data, '\n'), 0o600); err != nil {
		return err
	}

	// The key material: the harness's own home keeps it in .env, and a redirected
	// HOME would otherwise lose it. Absent is fine — the key may be in the
	// environment — so only a real file is copied.
	src := filepath.Join(os.Getenv("HOME"), ".tinycode", ".env")
	if body, err := os.ReadFile(src); err == nil {
		return os.WriteFile(filepath.Join(dir, ".env"), body, 0o600)
	}
	return nil
}

// stepBudgets is the step budget each configuration runs with: the variant's
// explicit max_steps, or the built-in default for its mode when it sets none.
// It goes into the knobs block (roadmap F5) so a later comparison can refuse
// two baselines produced under different step budgets.
func stepBudgets(configs []configuration) map[string]int {
	budgets := make(map[string]int, len(configs))
	defaults := agent.DefaultAgents()
	for _, cfg := range configs {
		budget := cfg.MaxSteps
		if budget == 0 {
			if a, ok := defaults[cfg.Mode]; ok {
				budget = a.MaxSteps
			}
		}
		if budget > 0 {
			budgets[cfg.Name] = budget
		}
	}
	return budgets
}

// attemptEnv is the child process's environment: the developer's inherited, HOME
// redirected to the attempt's own, and the fault name when this arm injects one.
// The fault travels in the environment so it reaches the process under test
// without a config key the product would have to carry forever.
func attemptEnv(homeDir string, cfg configuration) []string {
	env := append(os.Environ(), "HOME="+homeDir)
	if cfg.Fault != "" {
		env = append(env, fault.EnvName+"="+cfg.Fault)
	}
	return env
}
