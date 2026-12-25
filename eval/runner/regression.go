package main

// The regression baseline (roadmap F1's last piece): a stored measurement that a
// later run is compared against, so "this change made the agent worse" is a
// reading rather than an impression.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// regression is the comparison's outcome.
type regression struct {
	// Comparable is false when the two runs cannot be compared at all: a different
	// corpus, or a stored file without the attempts it needs.
	Comparable bool `json:"comparable"`
	// Rule is the decision rule, written down so a reader can disagree with it.
	Rule string `json:"rule"`
	// Regressed and Improved are "configuration/task" names.
	Regressed []string `json:"regressed,omitempty"`
	Improved  []string `json:"improved,omitempty"`
	// Unchanged counts the tasks the rule could decide, and Inconclusive the tasks
	// it declined to (a partial pass on either side).
	Unchanged    int `json:"unchanged"`
	Inconclusive int `json:"inconclusive"`
	// ReasonMix notes a per-configuration change in the recorded causes of
	// stops. It is a note, not a comparability gate: an outage changes the
	// mix without changing the experiment. Empty when either side did not
	// record reasons.
	ReasonMix []string `json:"reason_mix,omitempty"`
	// SamplingMismatch names configurations whose recorded sampling plan
	// differs between the reports. Their tasks are counted inconclusive; the
	// rest of the comparison still stands.
	SamplingMismatch []string `json:"sampling_mismatch,omitempty"`
	// Note says why the comparison is not comparable, when it is not.
	Note string `json:"note,omitempty"`
}

// regressionRule is the pre-registered test. With a handful of repetitions the
// noise is not measured, so only an unambiguous flip counts: a task the old run
// solved in *every* attempt and the new run solved in *none* is a regression, and
// the mirror is an improvement. Anything else is inconclusive and said so.
const regressionRule = "a task is regressed when the baseline solved it in every attempt and this run solved it in none; improved is the mirror; every other case is inconclusive"

// compareBaselines compares a stored report with a fresh one.
func compareBaselines(baseline, current baselineReport) regression {
	reg := regression{Comparable: true, Rule: regressionRule}
	if baseline.Corpus != "" && current.Corpus != "" && baseline.Corpus != current.Corpus {
		reg.Comparable = false
		reg.Note = fmt.Sprintf("the corpus changed since the baseline (%s → %s); per-task comparison would be meaningless", shortDigest(baseline.Corpus), shortDigest(current.Corpus))
		return reg
	}
	if len(baseline.Configurations) == 0 || len(baseline.Results) == 0 {
		reg.Comparable = false
		reg.Note = "the baseline file has no configurations or no attempts to compare against"
		return reg
	}

	// The budget is part of what was measured: `limited` is defined by it, and a
	// baseline made with a larger budget is not the same experiment. The first paid
	// run after F4 landed reported six "regressions" that were this difference.
	budgetKnown := baseline.Knobs.LimitedBudget > 0 && current.Knobs.LimitedBudget > 0
	if budgetKnown && baseline.Knobs.LimitedBudget != current.Knobs.LimitedBudget {
		reg.Comparable = false
		reg.Note = fmt.Sprintf("the limited budget changed since the baseline (%d → %d tokens), so the `limited` rows measure a different experiment",
			baseline.Knobs.LimitedBudget, current.Knobs.LimitedBudget)
		return reg
	}
	// A baseline written before the knobs were recorded cannot say what budget it
	// ran with. Its other rows are comparable; the `limited` ones are not, and they
	// are counted as inconclusive rather than reported as regressions.
	compareLimited := budgetKnown
	if !budgetKnown {
		reg.Note = "the baseline does not record -limited-budget, so the `limited` rows are counted as inconclusive; re-record the baseline to compare them"
	}
	// The step budget is the other knob that changes what was measured (roadmap
	// F5): 50 steps and 300 steps are two experiments, so a difference where both
	// sides recorded it refuses the comparison rather than reading one as the
	// other.
	if mismatch := stepBudgetMismatch(baseline.Knobs.MaxSteps, current.Knobs.MaxSteps); mismatch != "" {
		reg.Comparable = false
		reg.Note = mismatch
		return reg
	}
	if len(baseline.Knobs.MaxSteps) == 0 && len(current.Knobs.MaxSteps) > 0 {
		if reg.Note != "" {
			reg.Note += "; "
		}
		reg.Note += "the baseline does not record the step budget, so a step-budget difference cannot be ruled out"
	}
	reg.ReasonMix = reasonMixDifferences(baseline, current)
	skipConfig := samplingMismatches(baseline, current, &reg)

	oldTasks := taskOutcomes(baseline)
	nowTasks := taskOutcomes(current)
	for key, old := range oldTasks {
		if skippedConfig(key, skipConfig) {
			reg.Inconclusive++
			continue
		}
		if !compareLimited && strings.HasPrefix(key, "limited/") {
			reg.Inconclusive++
			continue
		}
		now, ok := nowTasks[key]
		if !ok {
			continue
		}
		switch {
		case old.passes == old.reps && now.passes == 0:
			reg.Regressed = append(reg.Regressed, key)
		case old.passes == 0 && now.passes == now.reps:
			reg.Improved = append(reg.Improved, key)
		case old.passes == old.reps && now.passes == now.reps:
			reg.Unchanged++
		case old.passes == 0 && now.passes == 0:
			reg.Unchanged++
		default:
			reg.Inconclusive++
		}
	}
	sort.Strings(reg.Regressed)
	sort.Strings(reg.Improved)
	return reg
}

// samplingMismatches records configurations whose configured sampling plan
// differs, and returns the names whose task rows stop being comparable. A nil
// plan is an old report that did not record sampling: unknown, not different.
func samplingMismatches(baseline, current baselineReport, reg *regression) map[string]bool {
	old := make(map[string]configSummary, len(baseline.Configurations))
	for _, cfg := range baseline.Configurations {
		old[cfg.Name] = cfg
	}
	skip := make(map[string]bool)
	for _, now := range current.Configurations {
		was, ok := old[now.Name]
		if !ok || was.Sampling == nil || now.Sampling == nil {
			continue
		}
		if samplingText(was.Sampling) == samplingText(now.Sampling) {
			continue
		}
		skip[now.Name] = true
		reg.SamplingMismatch = append(reg.SamplingMismatch,
			fmt.Sprintf("`%s`: sampling %s → %s", now.Name,
				samplingText(was.Sampling), samplingText(now.Sampling)))
	}
	sort.Strings(reg.SamplingMismatch)
	return skip
}

// skippedConfig reports whether a task key belongs to a configuration whose
// sampling changed.
func skippedConfig(key string, skip map[string]bool) bool {
	for name := range skip {
		if strings.HasPrefix(key, name+"/") {
			return true
		}
	}
	return false
}

// outcome is one task's attempts in one configuration.
type outcome struct {
	passes int
	reps   int
}

// taskOutcomes indexes a report's tasks by "configuration/task".
func taskOutcomes(report baselineReport) map[string]outcome {
	outcomes := make(map[string]outcome)
	for _, cfg := range report.Configurations {
		for _, tk := range cfg.Tasks {
			outcomes[cfg.Name+"/"+tk.Task] = outcome{passes: tk.Passes, reps: tk.Reps}
		}
	}
	return outcomes
}

// reasonMixDifferences compares the recorded stop causes per configuration,
// but only where both reports have reason data. A missing map is "not
// recorded", never a difference; a difference is a note, not a gate.
func reasonMixDifferences(baseline, current baselineReport) []string {
	old := make(map[string]configSummary, len(baseline.Configurations))
	for _, cfg := range baseline.Configurations {
		old[cfg.Name] = cfg
	}
	var notes []string
	for _, now := range current.Configurations {
		was, ok := old[now.Name]
		if !ok || was.Reasons == nil || now.Reasons == nil {
			continue
		}
		if reasonMixText(was.Reasons) == reasonMixText(now.Reasons) {
			continue
		}
		notes = append(notes, fmt.Sprintf("`%s`: %s → %s",
			now.Name, reasonMixText(was.Reasons), reasonMixText(now.Reasons)))
	}
	sort.Strings(notes)
	return notes
}

// reasonMixText renders a reason map deterministically for a note.
func reasonMixText(reasons map[string]map[string]int) string {
	stops := make([]string, 0, len(reasons))
	for stop := range reasons {
		stops = append(stops, stop)
	}
	sort.Strings(stops)
	var parts []string
	for _, stop := range stops {
		names := make([]string, 0, len(reasons[stop]))
		for reason := range reasons[stop] {
			names = append(names, reason)
		}
		sort.Strings(names)
		for _, reason := range names {
			parts = append(parts, fmt.Sprintf("%s/%s %d", stop, reason, reasons[stop][reason]))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// corpusDigest fingerprints a repository-task corpus: the task names and their
// TASK files, so a baseline says which corpus it measured.
func corpusDigest(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	hash := sha256.New()
	for _, name := range names {
		fmt.Fprintf(hash, "task %s\n", name)
		data, err := os.ReadFile(filepath.Join(dir, name, "TASK"))
		if err != nil {
			continue
		}
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// moduleCorpusDigest fingerprints the module-task corpus: the task names and
// their PROMPT files, so a model-axis report (roadmap F6) says which task set
// it measured and editing or adding a task makes two reports incomparable.
func moduleCorpusDigest(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	hash := sha256.New()
	for _, name := range names {
		fmt.Fprintf(hash, "task %s\n", name)
		data, err := os.ReadFile(filepath.Join(dir, name, "PROMPT"))
		if err != nil {
			continue
		}
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// corpusForRun is the fingerprint of whichever task set a run measured: the
// repository tasks under -repo-tasks, the module tasks otherwise. A hidden-test
// spike has no digest and returns "".
func corpusForRun(repoTasks, tasksDir, hidden string) string {
	switch {
	case repoTasks != "":
		digest, err := corpusDigest(repoTasks)
		if err != nil {
			return ""
		}
		return digest
	case hidden == "":
		digest, err := moduleCorpusDigest(tasksDir)
		if err != nil {
			return ""
		}
		return digest
	}
	return ""
}

// shortDigest is the first eight characters, for a message a person reads.
func shortDigest(digest string) string {
	if len(digest) > 8 {
		return digest[:8]
	}
	return digest
}

// printRegression writes the comparison, which is the section a release decision
// is read from.
func printRegression(w io.Writer, reg regression) {
	fmt.Fprintf(w, "\n## Regression against the baseline\n\n")
	if !reg.Comparable {
		fmt.Fprintf(w, "Not comparable — %s.\n", reg.Note)
		return
	}
	fmt.Fprintf(w, "Rule: %s.\n\n", reg.Rule)
	switch {
	case len(reg.Regressed) > 0:
		fmt.Fprintf(w, "**Regressed (%d):** %s\n\n", len(reg.Regressed), strings.Join(reg.Regressed, ", "))
	case len(reg.Improved) > 0:
		fmt.Fprintf(w, "No regressions; **improved (%d):** %s\n\n", len(reg.Improved), strings.Join(reg.Improved, ", "))
	default:
		fmt.Fprintf(w, "No regressions and no improvements the rule can decide.\n\n")
	}
	fmt.Fprintf(w, "Unchanged: %d task(s) decided; inconclusive: %d (a partial pass on one side).\n", reg.Unchanged, reg.Inconclusive)
	if len(reg.SamplingMismatch) > 0 {
		fmt.Fprintf(w, "\nSampling changed for these configurations, so their task rows are counted inconclusive:\n\n")
		for _, note := range reg.SamplingMismatch {
			fmt.Fprintf(w, "- %s\n", note)
		}
	}
	if len(reg.ReasonMix) > 0 {
		fmt.Fprintf(w, "\nReason mix changed (both sides recorded reasons; a note, not a comparability gate):\n\n")
		for _, note := range reg.ReasonMix {
			fmt.Fprintf(w, "- %s\n", note)
		}
	}
}

// loadBaseline reads a stored baseline.json.
func loadBaseline(path string) (baselineReport, error) {
	var report baselineReport
	data, err := os.ReadFile(path)
	if err != nil {
		return report, err
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, fmt.Errorf("parse %s: %w", path, err)
	}
	return report, nil
}

// stepBudgetMismatch reports the first shared configuration whose recorded step
// budget differs, or "" when none does. A missing map is not a difference: the
// caller notes that the budget was unrecorded and compares what it has.
func stepBudgetMismatch(old, now map[string]int) string {
	if len(old) == 0 || len(now) == 0 {
		return ""
	}
	names := make([]string, 0, len(old))
	for name := range old {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		before, ok := old[name]
		if !ok {
			continue
		}
		after, ok := now[name]
		if !ok {
			continue
		}
		if before != after {
			return fmt.Sprintf("the step budget changed since the baseline (`%s`: %d → %d steps), so the compared rows measure a different experiment", name, before, after)
		}
	}
	return ""
}
