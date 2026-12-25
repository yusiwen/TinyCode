package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yusiwen/tinycode/types"
)

// The aggregation, kept apart from the orchestration so it can be tested without
// spending money: everything here is a pure function of the results.

// taskSummary is one (configuration, task) cell.
type taskSummary struct {
	Task        string `json:"task"`
	Tier        int    `json:"tier"`
	Passes      int    `json:"passes"`
	Reps        int    `json:"reps"`
	Solved      bool   `json:"solved"`   // a majority of reps passed
	Agreed      bool   `json:"agreed"`   // every rep agreed
	Tampered    int    `json:"tampered"` // reps whose test files were edited
	Killed      int    `json:"killed"`   // reps the runner's bound stopped
	MedianSteps int    `json:"median_steps"`
	// MinSteps and MaxSteps are the observed range over the same non-killed
	// attempts the median uses; nil when every attempt was killed.
	MinSteps     *int           `json:"min_steps,omitempty"`
	MaxSteps     *int           `json:"max_steps,omitempty"`
	MedianTokens int            `json:"median_tokens"`
	Stops        map[string]int `json:"stops,omitempty"`
	// Reasons counts the recorded cause of a stop: stop -> reason -> attempts.
	// It is nil on a report written before reasons were recorded; a non-nil
	// map with no entry for a stop means the stop had no separate reason.
	Reasons map[string]map[string]int `json:"reasons,omitempty"`
	// EmptyCalls is the total number of empty responses these attempts paid
	// for. Nil means the record did not carry the count.
	EmptyCalls *int           `json:"empty_calls,omitempty"`
	Tools      map[string]int `json:"tools,omitempty"`
}

// tierSummary is one (configuration, tier) cell: the row a gradient is read from.
type tierSummary struct {
	Tier            int `json:"tier"`
	Tasks           int `json:"tasks"`
	Solved          int `json:"solved"`
	Passes          int `json:"passes"`
	Runs            int `json:"runs"`
	TokensPerSolved int `json:"tokens_per_solved"`
	MedianTokens    int `json:"median_tokens"`
}

// passKCell is one k's estimate: the probability that at least one of k attempts
// solves a task, averaged over the tasks that have at least k attempts.
type passKCell struct {
	K     int     `json:"k"`
	Tasks int     `json:"tasks"`
	Pass  float64 `json:"pass"`
}

// configSummary is one configuration's row.
type configSummary struct {
	Name            string `json:"name"`
	Mode            string `json:"mode"`
	MaxTokensPerRun int    `json:"max_tokens_per_run,omitempty"`
	// Sampling is the configured sampling plan for this configuration.
	// Nil means a report written before sampling was recorded.
	Sampling        *types.Sampling  `json:"sampling,omitempty"`
	Tasks           []taskSummary    `json:"tasks"`
	Tiers           []tierSummary    `json:"tiers"`
	Solved          int              `json:"solved"`
	TaskCount       int              `json:"task_count"`
	Passes          int              `json:"passes"`
	Runs            int              `json:"runs"`
	Agreement       float64          `json:"agreement"`
	MedianSteps     int              `json:"median_steps"`
	MinSteps        *int             `json:"min_steps,omitempty"`
	MaxSteps        *int             `json:"max_steps,omitempty"`
	MedianTokens    int              `json:"median_tokens"`
	TokensPerSolved int              `json:"tokens_per_solved"`
	Cost            types.CostTotals `json:"cost,omitempty"`
	Stops           map[string]int   `json:"stops,omitempty"`
	// Reasons counts the recorded cause of a stop: stop -> reason -> attempts.
	// Nil on a report written before reasons were recorded.
	Reasons        map[string]map[string]int `json:"reasons,omitempty"`
	EmptyCalls     *int                      `json:"empty_calls,omitempty"`
	Tools          map[string]int            `json:"tools,omitempty"`
	MissingRecords int                       `json:"missing_records"`
	// FailureClasses is how many attempts ended in each class of roadmap F5's
	// closed list (failureClasses). Every class is present; zero is a fact about
	// the corpus. Nil on a baseline written before the classification existed.
	FailureClasses map[string]int `json:"failure_classes,omitempty"`
	// Killed counts the attempts the runner's wall-clock bound stopped. They are
	// failures, and they are left out of the median and per-solved rows: their
	// steps and tokens are a prefix, not a result (issue #336).
	Killed int `json:"killed,omitempty"`
	// PassAtK is the unbiased pass@k estimate for k = 1..reps (issue #339). It is
	// empty when nothing was recorded, and a k with no task having that many
	// attempts is absent rather than zero.
	PassAtK []passKCell `json:"pass_at_k,omitempty"`
	// PassCaretK is pass^k — every one of k attempts solved — the reliability
	// counterpart of pass@k (roadmap F6).
	PassCaretK []passKCell `json:"pass_caret_k,omitempty"`
	// Model is the model(s) this arm ran on, as the record reported them. Empty
	// on a baseline written before the field existed.
	Model string `json:"model,omitempty"`
	// Fault is the fault this arm injected (roadmap F7); empty for the clean arm.
	Fault string `json:"fault,omitempty"`
	// TotalTokens is the token spend of all non-killed attempts, the cost axis of
	// the solve-versus-cost view (roadmap F6).
	TotalTokens int `json:"total_tokens,omitempty"`
}

// verdict is the question the spike exists to answer, answered.
type verdict struct {
	Complete bool     `json:"complete"`
	Met      bool     `json:"met"`
	Order    []string `json:"order"`
	Detail   string   `json:"detail"`
}

// gradientVerdict answers the second increment's question: is the declared top of
// the set harder than its declared bottom?
type gradientVerdict struct {
	Complete bool   `json:"complete"`
	Exist    bool   `json:"exist"`
	Detail   string `json:"detail"`
}

// headroomVerdict answers the third increment's question, and it is about the
// set rather than about the configurations: can any task defeat the default
// agent at all?
type headroomVerdict struct {
	Complete bool     `json:"complete"`
	Met      bool     `json:"met"`
	Failed   []string `json:"failed,omitempty"`
	Solved   []string `json:"solved,omitempty"`
	Detail   string   `json:"detail"`
}

// taskDifficulty is one task's measured difficulty, from the runs themselves
// rather than from the label attached to it.
type taskDifficulty struct {
	Task             string `json:"task"`
	DeclaredTier     int    `json:"declared_tier"`
	MeasuredBand     string `json:"measured_band"`
	MedianTokens     int    `json:"median_tokens"`
	MedianSteps      int    `json:"median_steps"`
	MedianDurationMS int64  `json:"median_duration_ms"`
	Solved           int    `json:"solved"`
	Tasks            int    `json:"tasks"`
}

// knobs are the settings a measurement was produced with. Two runs with a
// different budget or timeout measured different things, and the first paid run
// after F4 landed showed the cost of not recording them: a stored baseline made
// with a larger `limited` budget reported six "regressions" that were the budget.
type knobs struct {
	LimitedBudget  int `json:"limited_budget,omitempty"`
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// MaxSteps is the step budget each configuration ran with: a variant's
	// explicit value, or the agent's built-in default for its mode. It is a map
	// because arms can legitimately have different budgets (the F5 ablation runs
	// 50/150/300), and a comparison across two different budgets measured two
	// experiments.
	MaxSteps map[string]int `json:"max_steps,omitempty"`
}

// baselineReport is what gets committed.
type baselineReport struct {
	GeneratedAt    string           `json:"generated_at"`
	Knobs          knobs            `json:"knobs,omitempty"`
	Reps           int              `json:"reps"`
	Runs           int              `json:"runs"`
	Models         map[string]int   `json:"models,omitempty"`
	Configurations []configSummary  `json:"configurations"`
	Verdict        verdict          `json:"verdict"`
	Gradient       gradientVerdict  `json:"gradient"`
	Headroom       headroomVerdict  `json:"headroom"`
	Difficulty     []taskDifficulty `json:"difficulty"`
	// Corpus fingerprints the task set a run measured (repository tasks only), so
	// a later run can refuse to compare against a different one.
	Corpus string `json:"corpus,omitempty"`
	// AB is the pairwise comparison of the variants, present when more than one
	// ran (roadmap F2).
	AB []abComparison `json:"ab,omitempty"`
	// Regression is present only when a stored baseline was supplied.
	Regression *regression `json:"regression,omitempty"`
	Results    []runResult `json:"results"`
}

// summarise folds the attempts into the report the spike is judged on.
func summarise(results []runResult, configs []configuration) (baselineReport, error) {
	if len(results) == 0 {
		return baselineReport{}, fmt.Errorf("no results")
	}
	report := baselineReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Runs:        len(results),
		Results:     results,
	}
	seenReps := make(map[int]bool)
	for _, result := range results {
		seenReps[result.Rep] = true
	}
	report.Reps = len(seenReps)

	// Every attempt carries its class, including an attempt from a record written
	// before the field existed; the summary and the per-attempt rows never
	// disagree because both go through failureClassOf.
	for i := range results {
		if results[i].FailureClass == "" {
			results[i].FailureClass = failureClass(results[i])
		}
	}
	report.Results = results

	for _, cfg := range configs {
		summary := configSummary{
			Name:            cfg.Name,
			Mode:            cfg.Mode,
			MaxTokensPerRun: cfg.MaxTokensPerRun,
			Sampling:        cfg.samplingPlan(),
			Stops:           make(map[string]int),
			Reasons:         make(map[string]map[string]int),
			Tools:           make(map[string]int),
			Fault:           cfg.Fault,
		}
		byTask := make(map[string][]runResult)
		for _, result := range results {
			if result.Configuration != cfg.Name {
				continue
			}
			byTask[result.Task] = append(byTask[result.Task], result)
			if result.TrajectoryRun == "" {
				summary.MissingRecords++
			}
			if result.Stop != "" {
				summary.Stops[result.Stop]++
				addReasonCount(summary.Reasons, result.Stop, result.Reason)
			}
			addEmptyCalls(&summary.EmptyCalls, result.EmptyCalls)
			for tool, count := range result.Tools {
				summary.Tools[tool] += count
			}
			if result.Pass {
				summary.Passes++
			}
			if result.Killed {
				summary.Killed++
			}
			summary.Runs++
			if len(result.Cost) > 0 {
				if summary.Cost == nil {
					summary.Cost = make(types.CostTotals)
				}
				for unit, amount := range result.Cost {
					summary.Cost[unit] += amount
				}
			}
		}

		taskNames := make([]string, 0, len(byTask))
		for name := range byTask {
			taskNames = append(taskNames, name)
		}
		sort.Strings(taskNames)
		var steps, tokens []int
		agreed := 0
		for _, name := range taskNames {
			cell := summariseTask(name, byTask[name])
			summary.Tasks = append(summary.Tasks, cell)
			if cell.Solved {
				summary.Solved++
			}
			if cell.Agreed {
				agreed++
			}
			for _, result := range byTask[name] {
				// A killed attempt never reached a stop, so its counts are a prefix
				// of an attempt rather than the cost of one; the rows that describe
				// cost must not average it in (issue #336).
				if result.Killed {
					continue
				}
				steps = append(steps, result.Steps)
				tokens = append(tokens, result.Tokens)
			}
		}
		summary.FailureClasses = failureClassCounts(results, cfg.Name)
		summary.Model = modelsOf(results, cfg.Name)
		summary.TotalTokens = totalTokens(results, cfg.Name)
		summary.Tiers = summariseTiers(summary.Tasks)
		summary.PassAtK = passAtK(byTask, report.Reps)
		summary.PassCaretK = passCaretK(byTask, report.Reps)
		summary.TaskCount = len(taskNames)
		summary.MedianSteps = medianInt(steps)
		if lo, hi, ok := stepRange(steps); ok {
			summary.MinSteps, summary.MaxSteps = &lo, &hi
		}
		summary.MedianTokens = medianInt(tokens)
		if summary.Solved > 0 {
			total := 0
			for _, token := range tokens {
				total += token
			}
			summary.TokensPerSolved = total / summary.Solved
		}
		if len(taskNames) > 0 {
			summary.Agreement = float64(agreed) / float64(len(taskNames))
		}
		report.Configurations = append(report.Configurations, summary)
	}

	report.Models = make(map[string]int)
	for _, result := range results {
		if result.Model != "" {
			report.Models[result.Model]++
		}
	}
	report.Verdict = judge(report.Configurations)
	report.Gradient = judgeGradient(report.Configurations)
	report.Headroom = judgeHeadroom(report.Configurations)
	report.Difficulty = measureDifficulty(report.Configurations)
	return report, nil
}

// summariseTask folds one cell's attempts.
func summariseTask(name string, results []runResult) taskSummary {
	cell := taskSummary{
		Task: name, Reps: len(results),
		Stops: make(map[string]int), Reasons: make(map[string]map[string]int),
		Tools: make(map[string]int),
	}
	if len(results) > 0 {
		cell.Tier = results[0].Tier
	}
	var steps, tokens []int
	for _, result := range results {
		if result.Pass {
			cell.Passes++
		}
		if result.TestsModified {
			cell.Tampered++
		}
		if result.Stop != "" {
			cell.Stops[result.Stop]++
			addReasonCount(cell.Reasons, result.Stop, result.Reason)
		}
		addEmptyCalls(&cell.EmptyCalls, result.EmptyCalls)
		if result.Killed {
			cell.Killed++
		}
		for tool, count := range result.Tools {
			cell.Tools[tool] += count
		}
		if result.Killed {
			continue
		}
		steps = append(steps, result.Steps)
		tokens = append(tokens, result.Tokens)
	}
	cell.Solved = cell.Passes*2 > cell.Reps // a majority
	cell.Agreed = cell.Passes == 0 || cell.Passes == cell.Reps
	cell.MedianSteps = medianInt(steps)
	if lo, hi, ok := stepRange(steps); ok {
		cell.MinSteps, cell.MaxSteps = &lo, &hi
	}
	cell.MedianTokens = medianInt(tokens)
	return cell
}

// addReasonCount counts the recorded reason under its stop. A nil reason is not
// a reason: an old record stays distinguishable from one that recorded the
// stop's own name as its cause.
func addReasonCount(reasons map[string]map[string]int, stop string, reason *string) {
	if reasons == nil || reason == nil || *reason == "" {
		return
	}
	byReason := reasons[stop]
	if byReason == nil {
		byReason = make(map[string]int)
		reasons[stop] = byReason
	}
	byReason[*reason]++
}

// addEmptyCalls accumulates a count only from records that carried it. A
// config with no recorded values stays nil, which is what an old baseline
// reads back as; a recorded zero is a real total.
func addEmptyCalls(total **int, value *int) {
	if value == nil {
		return
	}
	if *total == nil {
		zero := 0
		*total = &zero
	}
	**total += *value
}

// judge answers the abandonment condition, stated before the data.
//
// It compares *solved tasks* rather than raw passes, because a task is the unit
// the measurement is about: three flaky reps of one task are not three tasks.
//
// The condition has three clauses, and the middle one was corrected before any
// data existed (see the issue's dated comment). The first version demanded
// "limited strictly more than plan", which is unsatisfiable when both solve
// nothing — and plan is read-only, so solving nothing is its expected result. A
// rule that fails for an arithmetic reason rather than a finding would have
// declared "abandon" before the run. The clauses now are:
//
//  1. build solves strictly more tasks than limited — the separation that matters;
//  2. limited solves at least as many as plan — a starved agent must not beat a
//     read-only one, and equality at zero is the expected floor, not a failure;
//  3. build solves at least half the task set — otherwise the tasks are beyond
//     the agent and what was measured is a floor, not a signal.
func judge(configs []configSummary) verdict {
	order := make([]string, 0, len(configs))
	byName := make(map[string]configSummary, len(configs))
	for _, cfg := range configs {
		order = append(order, cfg.Name)
		byName[cfg.Name] = cfg
	}
	sort.SliceStable(order, func(i, j int) bool {
		return byName[order[i]].Solved > byName[order[j]].Solved
	})

	result := verdict{Order: order}
	build, hasBuild := byName["build"]
	limited, hasLimited := byName["limited"]
	plan, hasPlan := byName["plan"]
	if !hasBuild || !hasLimited || !hasPlan {
		result.Detail = "the comparison needs all three configurations: build, limited and plan"
		return result
	}
	result.Complete = true
	summary := fmt.Sprintf("build %d/%d, limited %d/%d, plan %d/%d",
		build.Solved, build.TaskCount, limited.Solved, limited.TaskCount, plan.Solved, plan.TaskCount)
	switch {
	case build.Solved*2 < build.TaskCount:
		result.Detail = "the task set is beyond the agent, so the measurement is a floor — " + summary
	case build.Solved <= limited.Solved:
		result.Detail = "a budget-starved agent solved as many tasks as an unrestricted one, so the budget is not the variable — " + summary
	case limited.Solved < plan.Solved:
		result.Detail = "the read-only agent beat the starved one, which inverts the expected order — " + summary
	default:
		result.Met = true
		result.Detail = summary
	}
	return result
}

// medianInt returns the upper median: for an even count, the larger of the two
// middle values. A median is reported, not asserted, so rounding up is fine and
// a float would only invite a false precision.
func medianInt(values []int) int {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int(nil), values...)
	sort.Ints(sorted)
	return sorted[len(sorted)/2]
}

// stepRange returns the smallest and largest value, and false for no value:
// a cell with no usable attempt has no range to print and must not say 0.
func stepRange(values []int) (min, max int, ok bool) {
	if len(values) == 0 {
		return 0, 0, false
	}
	min, max = values[0], values[0]
	for _, value := range values[1:] {
		if value < min {
			min = value
		}
		if value > max {
			max = value
		}
	}
	return min, max, true
}

// stepsText renders a step count with its observed range. With one rep the
// range is a single draw, which says less than a bare median would suggest; a
// cell with no usable attempt has no range and says so instead of zero.
func stepsText(median int, minSteps, maxSteps *int, reps int) string {
	if minSteps == nil || maxSteps == nil {
		return "—"
	}
	if reps <= 1 {
		return fmt.Sprintf("%d (single draw)", median)
	}
	return fmt.Sprintf("%d (%d–%d)", median, *minSteps, *maxSteps)
}

// emptyCallsText prints the recorded count, or says the field was not recorded.
func emptyCallsText(count *int) string {
	if count == nil {
		return "empty not recorded"
	}
	return fmt.Sprintf("%d", *count)
}

// samplingText renders a configured plan. "unset" is a recorded fact on a new
// report; a nil plan is an old report that never recorded it.
func samplingText(plan *types.Sampling) string {
	if plan == nil {
		return "sampling not recorded"
	}
	var parts []string
	if plan.Temperature != nil {
		parts = append(parts, fmt.Sprintf("temperature %v", *plan.Temperature))
	}
	if plan.Seed != nil {
		parts = append(parts, fmt.Sprintf("seed %d", *plan.Seed))
	}
	if len(parts) == 0 {
		return "unset"
	}
	return strings.Join(parts, ", ")
}

// printSampling states the configured plan beside the models line, so a reader
// sees what a step count was produced under before comparing two reports.
func printSampling(w io.Writer, configs []configSummary) {
	if len(configs) == 0 {
		return
	}
	recorded := false
	parts := make([]string, 0, len(configs))
	for _, cfg := range configs {
		if cfg.Sampling != nil {
			recorded = true
		}
	}
	if !recorded {
		fmt.Fprintf(w, "\nSampling: sampling not recorded.\n\n")
		return
	}
	for _, cfg := range configs {
		parts = append(parts, fmt.Sprintf("`%s` %s", cfg.Name, samplingText(cfg.Sampling)))
	}
	fmt.Fprintf(w, "\nSampling (configured plan): %s.\n\n", strings.Join(parts, "; "))
}

// fillStepRanges derives min/max steps for a stored report's summaries from its
// results, which every baseline keeps. A baseline written before min_steps /
// max_steps existed therefore gains the range on -render, with no new run.
func fillStepRanges(report *baselineReport) {
	if report == nil || len(report.Results) == 0 {
		return
	}
	byConfig := make(map[string][]int)
	byTask := make(map[string][]int)
	for _, result := range report.Results {
		if result.Killed {
			continue
		}
		byConfig[result.Configuration] = append(byConfig[result.Configuration], result.Steps)
		key := result.Configuration + "\x00" + result.Task
		byTask[key] = append(byTask[key], result.Steps)
	}
	for i := range report.Configurations {
		cfg := &report.Configurations[i]
		if values := byConfig[cfg.Name]; len(values) > 0 {
			lo, hi, _ := stepRange(values)
			cfg.MinSteps, cfg.MaxSteps = &lo, &hi
		}
		for j := range cfg.Tasks {
			cell := &cfg.Tasks[j]
			if values := byTask[cfg.Name+"\x00"+cell.Task]; len(values) > 0 {
				lo, hi, _ := stepRange(values)
				cell.MinSteps, cell.MaxSteps = &lo, &hi
			}
		}
	}
}

// writeBaseline writes the two committed artifacts.
func writeBaseline(dir string, report baselineReport) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "baseline.json"), append(data, '\n'), 0o644); err != nil {
		return err
	}
	var markdown strings.Builder
	printMarkdown(&markdown, report)
	return os.WriteFile(filepath.Join(dir, "BASELINE.md"), []byte(markdown.String()), 0o644)
}

// printMarkdown renders the report for a human, which is how it gets read.
func printMarkdown(w io.Writer, report baselineReport) {
	fmt.Fprintf(w, "# The evaluation signal, measured\n\n")
	fmt.Fprintf(w, "Generated %s. `TINYCODE_EVAL=1 go run ./eval/runner`\n\n", report.GeneratedAt)
	fmt.Fprintf(w, "%d runs, %d repetitions per (configuration x task).\n\n", report.Runs, report.Reps)
	if report.Corpus != "" {
		fmt.Fprintf(w, "Corpus: `%s` (the task set this report measured; a comparison against another corpus is refused).\n\n", shortDigest(report.Corpus))
	}
	printKnobs(w, report)

	if len(report.Models) > 0 {
		names := make([]string, 0, len(report.Models))
		for name := range report.Models {
			names = append(names, name)
		}
		sort.Strings(names)
		fmt.Fprintf(w, "Models: %s\n\n", strings.Join(names, ", "))
	}
	printSampling(w, report.Configurations)
	if names := faultArmNames(report.Configurations); len(names) > 0 {
		fmt.Fprintf(w, "Faults injected (roadmap F7): %s; the clean arm ran in the same session.\n\n", strings.Join(names, ", "))
	}

	fmt.Fprintf(w, "| Configuration | Solved | Pass rate | Reps agreed | Steps (median, range) | Median tokens | Tokens per solved task | Killed | Stops | Empty calls | Model |\n")
	fmt.Fprintf(w, "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	killedTotal := 0
	for _, cfg := range report.Configurations {
		rate := 0.0
		if cfg.Runs > 0 {
			rate = float64(cfg.Passes) / float64(cfg.Runs)
		}
		killedTotal += cfg.Killed
		model := cfg.Model
		if model == "" {
			model = "—"
		}
		fmt.Fprintf(w, "| `%s` | %d/%d | %s | %.0f%% | %s | %d | %d | %d | %s | %s | %s |\n",
			cfg.Name, cfg.Solved, cfg.TaskCount, printRate(rate, cfg.Tasks, passRateMetric), cfg.Agreement*100,
			stepsText(cfg.MedianSteps, cfg.MinSteps, cfg.MaxSteps, report.Reps),
			cfg.MedianTokens, cfg.TokensPerSolved, cfg.Killed, stopsText(cfg.Stops, cfg.Reasons),
			emptyCallsText(cfg.EmptyCalls), model)
	}
	if killedTotal > 0 {
		// The numbers the kill invalidates have to say so, or a reader takes a
		// zero for a measured value (issue #336).
		fmt.Fprintf(w, "\n**%d attempt(s) were killed by the runner's wall-clock bound.** They count as failures and are excluded from the median steps, median tokens and tokens-per-solved-task rows: a killed attempt never reached a stop, so what it recorded is a prefix, not a result. Raise `-timeout` if they are a large share.\n", killedTotal)
	}
	printSolvedNonFinal(w, report.Results)

	fmt.Fprintf(w, "\n**Verdict.** ")
	if report.Verdict.Met {
		fmt.Fprintf(w, "The signal moves — %s. An evaluation framework has something to measure; whether it should be built is a separate argument, and the task set's own gradient is what it turns on.\n", report.Verdict.Detail)
	} else if !report.Verdict.Complete {
		fmt.Fprintf(w, "Not decided — %s.\n", report.Verdict.Detail)
	} else {
		fmt.Fprintf(w, "**The abandonment condition is met, against building the framework.** %s. Either the task set is too easy, the harness measures the wrong thing, or the noise is wider than the difference; what gets built next is a harder task set, not a framework.\n", report.Verdict.Detail)
	}

	if report.Regression != nil {
		printRegression(w, *report.Regression)
	}
	if len(report.AB) > 0 {
		printAB(w, report.AB)
	}
	printFailureClasses(w, report)
	printFaults(w, report)
	printPareto(w, report)

	// pass@k, which is the number a cost decision needs: a solved count says how
	// many tasks fell, this says how likely one attempt is to fall (issue #339).
	if len(report.Configurations) > 0 && anyPassAtK(report.Configurations) {
		fmt.Fprintf(w, "\n## pass@k\n\n")
		fmt.Fprintf(w, "The probability that at least one of k attempts solves a task, averaged over the tasks that have at least k attempts (the unbiased estimator, `1 - C(n-c,k)/C(n,k)`, where `n` is a task's attempts and `c` its passes). It is **not** a per-attempt success rate: with fewer than k attempts a task says nothing about that row and is left out. A killed attempt counts in `n` and not in `c`.\n\n")
		fmt.Fprintf(w, "| k | %s |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
		fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
		for k := 1; k <= report.Reps; k++ {
			fmt.Fprintf(w, "| %d |", k)
			for _, cfg := range report.Configurations {
				if value, ok := passAtKOf(cfg, k); ok {
					fmt.Fprintf(w, " %s |", printRate(value, cfg.Tasks, passAtKMetric(k)))
				} else {
					fmt.Fprintf(w, " — |")
				}
			}
			fmt.Fprintln(w)
		}
	}

	// pass^k is the other half of the question: pass@k asks whether any attempt
	// solved, pass^k whether every one did (roadmap F6). The gap is reliability,
	// which "reps agreed" only reports per task.
	if len(report.Configurations) > 0 && anyPassCaretK(report.Configurations) {
		fmt.Fprintf(w, "\n### pass^k\n\n")
		fmt.Fprintf(w, "The probability that **every** one of k attempts solves a task (`C(c,k)/C(n,k)`, averaged over the tasks that have at least k attempts) — the reliability counterpart of pass@k. A k=1 cell equals pass@1; the drop at k=reps is what the repeats agree on.\n\n")
		fmt.Fprintf(w, "| k | %s |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
		fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
		for k := 1; k <= report.Reps; k++ {
			fmt.Fprintf(w, "| %d |", k)
			for _, cfg := range report.Configurations {
				if value, ok := passCaretKOf(cfg, k); ok {
					fmt.Fprintf(w, " %s |", printRate(value, cfg.Tasks, passCaretKMetric(k)))
				} else {
					fmt.Fprintf(w, " — |")
				}
			}
			fmt.Fprintln(w)
		}
		if drops := passCaretKDrops(report.Configurations, report.Reps); len(drops) > 0 {
			fmt.Fprintf(w, "\nDrop from pass^1 to pass^%d: %s.\n", report.Reps, strings.Join(drops, "; "))
		}
	}

	// The gradient, which is what this increment was for: the same pass counts
	// per tier, so the reader does not have to derive a difficulty axis from a
	// flat list of tasks.
	fmt.Fprintf(w, "\n## The gradient\n\n| Tier | %s |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
	fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
	for _, tier := range allTiers(report.Configurations) {
		fmt.Fprintf(w, "| %d |", tier)
		for _, cfg := range report.Configurations {
			cell, ok := tierOf(cfg, tier)
			if !ok {
				fmt.Fprintf(w, " — |")
				continue
			}
			fmt.Fprintf(w, " %d/%d |", cell.Solved, cell.Tasks)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "\n| Tokens per solved task | %s |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
	fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
	for _, tier := range allTiers(report.Configurations) {
		fmt.Fprintf(w, "| %d |", tier)
		for _, cfg := range report.Configurations {
			cell, ok := tierOf(cfg, tier)
			if !ok || cell.Solved == 0 {
				fmt.Fprintf(w, " — |")
				continue
			}
			fmt.Fprintf(w, " %d |", cell.TokensPerSolved)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "\n**Gradient.** ")
	if report.Gradient.Exist {
		fmt.Fprintf(w, "The set is harder at the top than at the bottom — %s. A change can now be measured against a difficulty axis instead of a flat pass rate.\n", report.Gradient.Detail)
	} else if !report.Gradient.Complete {
		fmt.Fprintf(w, "Not decided — %s.\n", report.Gradient.Detail)
	} else {
		fmt.Fprintf(w, "**The condition for this increment is met, against calling the set graded.** %s: tier 3 is solved as often as tier 1, so the new tasks are longer, not harder. What gets built next is a difficulty axis that actually binds.\n", report.Gradient.Detail)
	}

	// Headroom: whether the set can defeat the default agent at all, which is a
	// property of the set and not of the configuration table above.
	fmt.Fprintf(w, "\n## Headroom\n\n")
	if report.Headroom.Met {
		fmt.Fprintf(w, "%s: %s.\n", report.Headroom.Detail, strings.Join(report.Headroom.Failed, ", "))
	} else if !report.Headroom.Complete {
		fmt.Fprintf(w, "Not decided — %s.\n", report.Headroom.Detail)
	} else {
		fmt.Fprintf(w, "**The condition for this increment is met, against the set having headroom.** %s.\n", report.Headroom.Detail)
	}

	// Difficulty measured rather than declared, in the order the measurement put
	// the tasks in: the previous increment found a declared tier is a guess.
	if len(report.Difficulty) > 0 {
		fmt.Fprintf(w, "\n## Difficulty, measured\n\n")
		fmt.Fprintf(w, "| Task | Declared tier | Measured band | Median tokens | Median steps | Solved |\n")
		fmt.Fprintf(w, "| --- | --- | --- | --- | --- | --- |\n")
		for _, row := range report.Difficulty {
			fmt.Fprintf(w, "| `%s` | %d | %s | %d | %d | %d/%d |\n",
				row.Task, row.DeclaredTier, row.MeasuredBand, row.MedianTokens, row.MedianSteps, row.Solved, row.Tasks)
		}
		fmt.Fprintf(w, "\nThe bands are thirds of this table's own token order, so they describe this run and not a label. "+
			"A task whose measured band differs from its declared tier is a task whose label was a guess.\n")
	}

	printCoverage(w, report)
	fmt.Fprintf(w, "\n## Per task\n\n| Task | %s |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
	fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
	for index, cell := range firstConfiguration(report.Configurations).Tasks {
		fmt.Fprintf(w, "| `%s` (t%d) |", cell.Task, cell.Tier)
		for _, cfg := range report.Configurations {
			if index >= len(cfg.Tasks) {
				fmt.Fprintf(w, " — |")
				continue
			}
			got := cfg.Tasks[index]
			mark := fmt.Sprintf("%d/%d", got.Passes, got.Reps)
			if got.Tampered > 0 {
				mark += fmt.Sprintf(" (%d tampered)", got.Tampered)
			}
			mark += " · steps " + stepsText(got.MedianSteps, got.MinSteps, got.MaxSteps, got.Reps)
			mark += " · empty calls " + emptyCallsText(got.EmptyCalls)
			fmt.Fprintf(w, " %s |", mark)
		}
		fmt.Fprintln(w)
	}

	// The process section is part of the committed report, not only of the
	// terminal: it is the half of the grade that needs the trajectories, and a
	// `-render` regenerates it from the stored results without spending anything.
	if names := configurationNames(report.Configurations); len(report.Results) > 0 && hasProcess(report.Results) {
		fmt.Fprint(w, renderProcess(report.Results, names))
	}

	fmt.Fprintf(w, "\n## What the numbers are\n\n")
	fmt.Fprintf(w, "- **Solved** counts tasks where a majority of repetitions passed, graded by the task's own `go test ./...`.\n")
	fmt.Fprintf(w, "- **Reps agreed** is the fraction of tasks where every repetition reached the same verdict: the noise floor, not a confidence interval.\n")
	fmt.Fprintf(w, "- **Tokens per solved task** is the whole configuration's token spend divided by its solved tasks, including what the failed attempts burned.\n")
	fmt.Fprintf(w, "- A run whose test files were edited counts as a failure and is marked `tampered`: a pass obtained by weakening the test is not a pass.\n")
	fmt.Fprintf(w, "- Metrics come from the run's trajectory (`agent.ListRuns`), not from this runner's own bookkeeping.\n")
	fmt.Fprintf(w, "- Bracketed numbers are 95%% percentile intervals from a task-clustered bootstrap (%d resamples of the %d tasks with replacement, seed %d): the resampling unit is the task, because a task's repetitions are not independent draws. `Reps agreed` stays the per-task noise floor; an interval is the uncertainty of the estimate, not a significance test.\n",
		bootstrapResamples, firstConfiguration(report.Configurations).TaskCount, bootstrapSeed)
}

// stopsText renders the stop vocabulary in a fixed order, so a report diff is
// readable.
func stopsText(stops map[string]int, reasons map[string]map[string]int) string {
	if len(stops) == 0 {
		return "—"
	}
	order := []string{"final", "budget", "blocked", "step_limit", "cancelled", "error"}
	var parts []string
	seen := make(map[string]bool)
	for _, name := range order {
		if count, ok := stops[name]; ok && count > 0 {
			parts = append(parts, stopText(name, count, reasons[name]))
			seen[name] = true
		}
	}
	rest := make([]string, 0)
	for name, count := range stops {
		if !seen[name] && count > 0 {
			rest = append(rest, stopText(name, count, reasons[name]))
		}
	}
	sort.Strings(rest)
	parts = append(parts, rest...)
	return strings.Join(parts, ", ")
}

// stopText renders one stop count and, when reasons were recorded for it, the
// reasons that differ from the stop itself. An old record has no reason map:
// for the two stops whose cause used to be ambiguous (error, cancelled) the
// report says so rather than guessing a class.
func stopText(stop string, count int, reasons map[string]int) string {
	text := fmt.Sprintf("%s %d", stop, count)
	extras := make([]string, 0, len(reasons))
	recorded := 0
	for reason, n := range reasons {
		recorded += n
		if n > 0 && reason != stop {
			extras = append(extras, fmt.Sprintf("%s %d", reason, n))
		}
	}
	if missing := count - recorded; missing > 0 && (stop == "error" || stop == "cancelled") {
		// An old record has no reason map; a mixed one can have both kinds.
		extras = append(extras, fmt.Sprintf("reason not recorded %d", missing))
	}
	if len(extras) > 0 {
		sort.Strings(extras)
		return text + " (" + strings.Join(extras, ", ") + ")"
	}
	return text
}

// solvedNonFinalPanel returns the attempts whose stop contradicts the reading a
// stop-only report invites: the grade passed, but the run did not end `final`.
// That is the one direction worth a panel; a final stop with a failed grade is
// an ordinary wrong answer and belongs to failure_class, not here.
func solvedNonFinalPanel(results []runResult) []runResult {
	rows := make([]runResult, 0)
	for _, result := range results {
		if result.Pass && result.Stop != "" && result.Stop != types.RunStopFinal {
			rows = append(rows, result)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Stop != rows[j].Stop {
			return rows[i].Stop < rows[j].Stop
		}
		ri, rj := reasonText(rows[i]), reasonText(rows[j])
		if ri != rj {
			return ri < rj
		}
		if rows[i].Configuration != rows[j].Configuration {
			return rows[i].Configuration < rows[j].Configuration
		}
		if rows[i].Task != rows[j].Task {
			return rows[i].Task < rows[j].Task
		}
		return rows[i].Rep < rows[j].Rep
	})
	return rows
}

// reasonText is what the panel prints in its Reason column. A stop that is its
// own cause (budget, blocked, step_limit) has no separate reason to show; for
// the stops whose cause used to be ambiguous, an old record says so.
func reasonText(result runResult) string {
	if result.Reason != nil && *result.Reason != "" {
		return *result.Reason
	}
	if result.Stop == types.RunStopError || result.Stop == types.RunStopCancelled {
		return "reason not recorded"
	}
	return "—"
}

// printSolvedNonFinal writes the panel from results, so a stored baseline can
// be re-rendered after reasons were added without paying for a new run.
func printSolvedNonFinal(w io.Writer, results []runResult) {
	rows := solvedNonFinalPanel(results)
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(w, "\n## Solved with a non-final stop\n\n")
	fmt.Fprintf(w, "%d attempt(s) passed the grade while ending non-final. `stop` says how the run ended, not whether the work was done; a report grouped by `stop` alone would count these as failures. `limited`/`budget` is the documented expected case: the work landed before the budget cut the run.\n\n", len(rows))

	stops := make(map[string]int)
	reasons := make(map[string]map[string]int)
	for _, row := range rows {
		stops[row.Stop]++
		if row.Reason != nil && *row.Reason != "" {
			if reasons[row.Stop] == nil {
				reasons[row.Stop] = make(map[string]int)
			}
			reasons[row.Stop][*row.Reason]++
		}
	}
	fmt.Fprintf(w, "By stop and reason: %s.\n\n", stopsText(stops, reasons))
	fmt.Fprintf(w, "| Configuration | Task | Rep | Stop | Reason |\n| --- | --- | --- | --- | --- |\n")
	for _, row := range rows {
		fmt.Fprintf(w, "| `%s` | `%s` | %d | %s | %s |\n",
			row.Configuration, row.Task, row.Rep, row.Stop, reasonText(row))
	}
}

func columnNames(configs []configSummary) []string {
	names := make([]string, 0, len(configs))
	for _, cfg := range configs {
		names = append(names, "`"+cfg.Name+"`")
	}
	return names
}

func firstConfiguration(configs []configSummary) configSummary {
	if len(configs) == 0 {
		return configSummary{}
	}
	return configs[0]
}

// summariseTiers folds the task cells into one row per tier.
func summariseTiers(tasks []taskSummary) []tierSummary {
	byTier := make(map[int][]taskSummary)
	for _, cell := range tasks {
		byTier[cell.Tier] = append(byTier[cell.Tier], cell)
	}
	tiers := make([]int, 0, len(byTier))
	for tier := range byTier {
		tiers = append(tiers, tier)
	}
	sort.Ints(tiers)
	out := make([]tierSummary, 0, len(tiers))
	for _, tier := range tiers {
		row := tierSummary{Tier: tier, Tasks: len(byTier[tier])}
		var tokens []int
		for _, cell := range byTier[tier] {
			row.Passes += cell.Passes
			row.Runs += cell.Reps
			if cell.Solved {
				row.Solved++
			}
			for i := 0; i < cell.Reps; i++ {
				tokens = append(tokens, cell.MedianTokens)
			}
		}
		row.MedianTokens = medianInt(tokens)
		if row.Solved > 0 {
			total := 0
			for _, value := range tokens {
				total += value
			}
			row.TokensPerSolved = total / row.Solved
		}
		out = append(out, row)
	}
	return out
}

// judgeGradient answers this increment's condition, stated in the issue before
// any data: build must solve a strictly smaller fraction of the hardest tier
// than of the easiest.
//
// Fractions rather than counts, because the tiers do not hold the same number of
// tasks: three of three is not "harder" than six of six.
func judgeGradient(configs []configSummary) gradientVerdict {
	var build configSummary
	found := false
	for _, cfg := range configs {
		if cfg.Name == "build" {
			build, found = cfg, true
			break
		}
	}
	if !found {
		return gradientVerdict{Detail: "the gradient is read from the build configuration, which was not run"}
	}
	var easy, hard *tierSummary
	for index := range build.Tiers {
		switch build.Tiers[index].Tier {
		case 1:
			easy = &build.Tiers[index]
		case 3:
			hard = &build.Tiers[index]
		}
	}
	if easy == nil || hard == nil {
		return gradientVerdict{Detail: "the gradient needs both tier 1 and tier 3 in the set"}
	}
	if easy.Tasks == 0 || hard.Tasks == 0 {
		return gradientVerdict{Detail: "a tier has no tasks, so no rate can be read"}
	}
	easyRate := float64(easy.Solved) / float64(easy.Tasks)
	hardRate := float64(hard.Solved) / float64(hard.Tasks)
	detail := fmt.Sprintf("tier 1 %d/%d (%.0f%%), tier 3 %d/%d (%.0f%%)",
		easy.Solved, easy.Tasks, easyRate*100, hard.Solved, hard.Tasks, hardRate*100)
	if hardRate < easyRate {
		return gradientVerdict{Complete: true, Exist: true, Detail: detail}
	}
	return gradientVerdict{Complete: true, Exist: false, Detail: detail}
}

// allTiers lists every tier any configuration reported, in order.
func allTiers(configs []configSummary) []int {
	seen := make(map[int]bool)
	for _, cfg := range configs {
		for _, row := range cfg.Tiers {
			seen[row.Tier] = true
		}
	}
	tiers := make([]int, 0, len(seen))
	for tier := range seen {
		tiers = append(tiers, tier)
	}
	sort.Ints(tiers)
	return tiers
}

// tierOf finds one configuration's row for one tier.
func tierOf(cfg configSummary, tier int) (tierSummary, bool) {
	for _, row := range cfg.Tiers {
		if row.Tier == tier {
			return row, true
		}
	}
	return tierSummary{}, false
}

// judgeHeadroom answers the third increment's condition: can any task defeat the
// default configuration, and does the set still contain one it solves?
//
// Both halves matter. A set nobody solves has no headroom either — it has a wall,
// and a wall measures the task, not the agent's improvement.
func judgeHeadroom(configs []configSummary) headroomVerdict {
	var build configSummary
	found := false
	for _, cfg := range configs {
		if cfg.Name == "build" {
			build, found = cfg, true
			break
		}
	}
	if !found {
		return headroomVerdict{Detail: "headroom is read from the build configuration, which was not run"}
	}
	if len(build.Tasks) == 0 {
		return headroomVerdict{Detail: "no task results to read"}
	}
	result := headroomVerdict{Complete: true}
	for _, cell := range build.Tasks {
		if cell.Solved {
			result.Solved = append(result.Solved, cell.Task)
		} else {
			result.Failed = append(result.Failed, cell.Task)
		}
	}
	sort.Strings(result.Solved)
	sort.Strings(result.Failed)
	switch {
	case len(result.Failed) == 0:
		result.Detail = fmt.Sprintf("no task defeated the default configuration (%d solved)", len(result.Solved))
	case len(result.Solved) == 0:
		result.Detail = fmt.Sprintf("no task was solved by the default configuration (%d failed), so the set is a wall", len(result.Failed))
	default:
		result.Met = true
		result.Detail = fmt.Sprintf("%d of %d tasks defeated the default configuration and %d were still solved",
			len(result.Failed), len(result.Failed)+len(result.Solved), len(result.Solved))
	}
	return result
}

// measureDifficulty orders the tasks by what the runs cost and bands them by
// cost, because the last increment showed a declared tier is a guess: the spread
// inside one declared tier was wider than the gap between two of them.
//
// The bands come from the default configuration's own median token spend, split
// into thirds of the task list, so "cheap, middle, expensive" is a statement about
// this run rather than about a label.
func measureDifficulty(configs []configSummary) []taskDifficulty {
	var build configSummary
	found := false
	for _, cfg := range configs {
		if cfg.Name == "build" {
			build, found = cfg, true
			break
		}
	}
	if !found {
		return nil
	}
	out := make([]taskDifficulty, 0, len(build.Tasks))
	for _, cell := range build.Tasks {
		out = append(out, taskDifficulty{
			Task:         cell.Task,
			DeclaredTier: cell.Tier,
			MedianTokens: cell.MedianTokens,
			MedianSteps:  cell.MedianSteps,
			Solved:       cell.Passes,
			Tasks:        cell.Reps,
		})
	}
	// Most expensive first: the order the difficulty actually has.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].MedianTokens != out[j].MedianTokens {
			return out[i].MedianTokens > out[j].MedianTokens
		}
		if out[i].MedianSteps != out[j].MedianSteps {
			return out[i].MedianSteps > out[j].MedianSteps
		}
		return out[i].Task < out[j].Task
	})
	third := len(out) / 3
	if third == 0 {
		third = 1
	}
	for index := range out {
		switch {
		case index < third:
			out[index].MeasuredBand = "expensive"
		case index < len(out)-third:
			out[index].MeasuredBand = "middle"
		default:
			out[index].MeasuredBand = "cheap"
		}
	}
	return out
}

// passAtK computes the unbiased estimator for every k with enough attempts.
//
// For one task with n attempts and c passes, the probability that a sample of k
// attempts contains at least one pass is 1 - C(n-c,k)/C(n,k). The estimate for the
// set is the mean over the tasks that have at least k attempts — a task with fewer
// than k attempts says nothing about k, so it is left out rather than counted as
// zero (issue #339).
//
// A killed attempt is an attempt: it is counted in n and not in c. Dropping it
// would report the success rate of the attempts that were allowed to finish, which
// is a different and flattering number.
func passAtK(byTask map[string][]runResult, reps int) []passKCell {
	if reps <= 0 {
		return nil
	}
	var cells []passKCell
	for k := 1; k <= reps; k++ {
		var sum float64
		tasks := 0
		for _, results := range byTask {
			n := len(results)
			if n < k {
				continue
			}
			c := 0
			for _, result := range results {
				if result.Pass {
					c++
				}
			}
			sum += 1 - float64(combinations(n-c, k))/float64(combinations(n, k))
			tasks++
		}
		if tasks == 0 {
			continue
		}
		cells = append(cells, passKCell{K: k, Tasks: tasks, Pass: sum / float64(tasks)})
	}
	return cells
}

// combinations is n choose k, the binomial coefficient. The values are small (a
// handful of attempts), so the multiplicative form is exact for this use and does
// not overflow.
func combinations(n, k int) int64 {
	if k < 0 || n < 0 || k > n {
		return 0
	}
	result := int64(1)
	for i := 1; i <= k; i++ {
		result = result * int64(n-k+i) / int64(i)
	}
	return result
}

// passAtKFor groups the flat results by task for one configuration, so a render
// that only has baseline.json can derive pass@k without re-running anything.
func passAtKFor(results []runResult, configuration string, reps int) []passKCell {
	byTask := make(map[string][]runResult)
	for _, result := range results {
		if result.Configuration != configuration {
			continue
		}
		byTask[result.Task] = append(byTask[result.Task], result)
	}
	return passAtK(byTask, reps)
}

// anyPassAtK reports whether the report has anything to say about pass@k.
func anyPassAtK(configs []configSummary) bool {
	for _, cfg := range configs {
		if len(cfg.PassAtK) > 0 {
			return true
		}
	}
	return false
}

// passAtKOf is one configuration's estimate for one k.
func passAtKOf(cfg configSummary, k int) (float64, bool) {
	for _, cell := range cfg.PassAtK {
		if cell.K == k {
			return cell.Pass, true
		}
	}
	return 0, false
}

// configurationNames lists the configurations in the report's order.
func configurationNames(configs []configSummary) []string {
	names := make([]string, 0, len(configs))
	for _, cfg := range configs {
		names = append(names, cfg.Name)
	}
	return names
}

// hasProcess reports whether any attempt carries process data: a baseline written
// before that dimension existed renders the rest of the report and skips it.
func hasProcess(results []runResult) bool {
	for _, r := range results {
		if r.Process != nil {
			return true
		}
	}
	return false
}

// printKnobs states the settings the run was produced with. The step budgets
// are printed per configuration because that is how the runner records them: a
// baseline whose arms had different budgets says so here (roadmap F5).
func printKnobs(w io.Writer, report baselineReport) {
	if report.Knobs.LimitedBudget <= 0 && report.Knobs.TimeoutSeconds <= 0 && len(report.Knobs.MaxSteps) == 0 {
		return
	}
	var parts []string
	if report.Knobs.LimitedBudget > 0 {
		parts = append(parts, fmt.Sprintf("`-limited-budget %d`", report.Knobs.LimitedBudget))
	}
	if report.Knobs.TimeoutSeconds > 0 {
		parts = append(parts, fmt.Sprintf("`-timeout %ds`", report.Knobs.TimeoutSeconds))
	}
	if len(report.Knobs.MaxSteps) > 0 {
		var budgets []string
		// In the report's configuration order, so a diff stays readable; a
		// budget for a configuration not in the report is still printed.
		seen := make(map[string]bool)
		for _, cfg := range report.Configurations {
			if budget, ok := report.Knobs.MaxSteps[cfg.Name]; ok {
				budgets = append(budgets, fmt.Sprintf("`%s` %d", cfg.Name, budget))
				seen[cfg.Name] = true
			}
		}
		var rest []string
		for name := range report.Knobs.MaxSteps {
			if !seen[name] {
				rest = append(rest, name)
			}
		}
		sort.Strings(rest)
		for _, name := range rest {
			budgets = append(budgets, fmt.Sprintf("`%s` %d", name, report.Knobs.MaxSteps[name]))
		}
		parts = append(parts, "step budgets "+strings.Join(budgets, ", "))
	}
	fmt.Fprintf(w, "Knobs: %s.\n\n", strings.Join(parts, ", "))
}

// printFailureClasses renders F5's outcome classification: one row per class of
// the closed list, one column per configuration, zeros included.
func printFailureClasses(w io.Writer, report baselineReport) {
	if len(report.Configurations) == 0 || len(report.Results) == 0 {
		return
	}
	fmt.Fprintf(w, "\n## Failure classes\n\n")
	fmt.Fprintf(w, "Each attempt's outcome class (roadmap F5). `stop` says how the run ended and the grade says whether the work was done; the class is the outcome and separates a wrong fix from a harness error. Every class is printed, zero included: a class no attempt produced is a fact about the corpus, not an absence.\n\n")
	fmt.Fprintf(w, "| Class | %s |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
	fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
	for _, class := range failureClasses {
		fmt.Fprintf(w, "| `%s` |", class)
		for _, cfg := range report.Configurations {
			counts := cfg.FailureClasses
			if counts == nil {
				counts = failureClassCounts(report.Results, cfg.Name)
			}
			fmt.Fprintf(w, " %d |", counts[class])
		}
		fmt.Fprintln(w)
	}
}
