package main

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/yusiwen/tinycode/internal/fault"
)

// Fault arms (roadmap F7): one fault per arm, the clean arm in the same session.
// The flags are off by default, so a run without them is the experiment it was
// before this file existed.

// faultFlags is the selection the -fault-* flags make.
type faultFlags struct {
	BashTimeout         bool
	RunTestsUnparseable bool
	ReadFileTruncated   bool
	Provider429         bool
	EmptySuccess        bool
}

// selectedFaults lists the enabled faults in report order.
func selectedFaults(f faultFlags) []string {
	var names []string
	if f.BashTimeout {
		names = append(names, fault.BashTimeout)
	}
	if f.RunTestsUnparseable {
		names = append(names, fault.RunTestsUnparseable)
	}
	if f.ReadFileTruncated {
		names = append(names, fault.ReadFileTruncated)
	}
	if f.Provider429 {
		names = append(names, fault.Provider429)
	}
	if f.EmptySuccess {
		names = append(names, fault.EmptySuccess)
	}
	return names
}

// faultConfigurations builds the arms: the clean arm first, then one arm per
// fault. They run in the same session, so a fault arm is compared with the clean
// arm measured under the same conditions rather than against a stored baseline.
func faultConfigurations(names []string) []configuration {
	arms := []configuration{{Name: "clean", Mode: "build"}}
	for _, name := range names {
		arms = append(arms, configuration{Name: name, Mode: "build", Fault: name})
	}
	return arms
}

// faultArms returns the configurations that carry a fault, in report order.
func faultArms(configs []configSummary) []configSummary {
	var arms []configSummary
	for _, cfg := range configs {
		if cfg.Fault != "" {
			arms = append(arms, cfg)
		}
	}
	return arms
}

// faultArmNames lists the faults a report injected, for the header line.
func faultArmNames(configs []configSummary) []string {
	var names []string
	for _, cfg := range faultArms(configs) {
		names = append(names, "`"+cfg.Fault+"`")
	}
	return names
}

// smokeDefect is one task the clean arm solved and a fault arm did not solve in
// any attempt — the only defect the first pass may name: at reps=2 no
// cross-repetition spread is estimable, so the rule's normal comparison cannot
// run and the smoke test is what is left.
type smokeDefect struct {
	Arm   string
	Tasks []string
}

// smokeDefects compares every fault arm with the clean arm task by task.
func smokeDefects(configs []configSummary) (clean *configSummary, defects []smokeDefect) {
	for i := range configs {
		if configs[i].Name == "clean" && configs[i].Fault == "" {
			clean = &configs[i]
			break
		}
	}
	if clean == nil {
		return nil, nil
	}
	cleanSolved := solvedSet(*clean)
	for _, arm := range faultArms(configs) {
		armSolved := solvedSet(arm)
		var lost []string
		for task := range cleanSolved {
			if !armSolved[task] {
				lost = append(lost, task)
			}
		}
		sort.Strings(lost)
		if len(lost) > 0 {
			defects = append(defects, smokeDefect{Arm: arm.Name, Tasks: lost})
		}
	}
	return clean, defects
}

// solvedSet is the tasks an arm solved by majority, the same unit the rest of the
// report counts.
func solvedSet(cfg configSummary) map[string]bool {
	out := make(map[string]bool, len(cfg.Tasks))
	for _, cell := range cfg.Tasks {
		if cell.Solved {
			out[cell.Task] = true
		}
	}
	return out
}

// printFaults writes the robustness section: the clean arm and every fault arm,
// the fault named in its row, and the smoke-test comparison against the clean
// arm. It is absent on a report that injected no fault.
func printFaults(w io.Writer, report baselineReport) {
	arms := faultArms(report.Configurations)
	if len(arms) == 0 {
		return
	}
	var clean *configSummary
	for i := range report.Configurations {
		if report.Configurations[i].Name == "clean" && report.Configurations[i].Fault == "" {
			clean = &report.Configurations[i]
			break
		}
	}
	fmt.Fprintf(w, "\n## When a tool fails\n\n")
	fmt.Fprintf(w, "Fault injection (roadmap F7): one fault per arm, and the clean arm was run in the same session, so each fault arm is compared with the clean arm under the same conditions rather than against a stored baseline. The rule, registered before the run: a fault arm whose solve rate falls below the clean arm's by more than the clean arm's own cross-repetition spread is a **harness defect**; at `reps=2` no spread is estimable, so the first pass is a smoke test and may name a defect only when the clean arm solves a task the fault arm does not.\n\n")
	fmt.Fprintf(w, "| Arm | Fault | Solved | Pass rate | vs clean |\n| --- | --- | --- | --- | --- |\n")
	// The clean arm first, then every fault arm in report order.
	ordered := append([]configSummary(nil), arms...)
	if clean != nil {
		ordered = append([]configSummary{*clean}, ordered...)
	}
	for _, cfg := range ordered {
		name := "`" + cfg.Name + "`"
		describe := "—"
		if cfg.Fault != "" {
			describe = fault.Description(cfg.Fault)
		}
		vs := "—"
		if clean != nil && cfg.Name != clean.Name {
			vs = fmt.Sprintf("%+d solved", cfg.Solved-clean.Solved)
		}
		rate := 0.0
		if cfg.Runs > 0 {
			rate = float64(cfg.Passes) / float64(cfg.Runs)
		}
		fmt.Fprintf(w, "| %s | %s | %d/%d | %s | %s |\n",
			name, describe, cfg.Solved, cfg.TaskCount, printRate(rate, cfg.Tasks, passRateMetric), vs)
	}
	if clean == nil {
		fmt.Fprintf(w, "\nNo clean arm is in this report, so the comparison the section is for cannot be made.\n")
		return
	}
	_, defects := smokeDefects(report.Configurations)
	defectByArm := make(map[string][]string, len(defects))
	for _, d := range defects {
		defectByArm[d.Arm] = d.Tasks
	}
	var found []string
	var cleanArms []string
	for _, arm := range arms {
		if tasks := defectByArm[arm.Name]; len(tasks) > 0 {
			quoted := make([]string, len(tasks))
			for i, task := range tasks {
				quoted[i] = "`" + task + "`"
			}
			found = append(found, fmt.Sprintf("`%s` lost %s", arm.Name, strings.Join(quoted, ", ")))
		} else {
			cleanArms = append(cleanArms, "`"+arm.Name+"`")
		}
	}
	fmt.Fprintf(w, "\n**Smoke verdict (reps=%d).** ", report.Reps)
	if len(found) == 0 {
		fmt.Fprintf(w, "No fault arm lost a task the clean arm solved (%s kept every solve, or the clean arm solved nothing): the smoke test names no defect.\n", strings.Join(cleanArms, ", "))
		return
	}
	fmt.Fprintf(w, "The clean arm solved %d task(s); the rule may name a defect only where the clean arm solved and the fault arm did not: %s. That is a smoke-test candidate, not the rule's spread comparison.\n",
		clean.Solved, strings.Join(found, "; "))
}
