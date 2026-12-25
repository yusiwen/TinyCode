package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// The model axis and its two report views (roadmap F6): pass^k beside pass@k, and
// a solve-versus-cost frontier so a configuration that keeps its solve count at
// twice the tokens is visible as dominated rather than read out of two tables.

// passCaretK is pass^k: the probability that every one of k attempts solves the
// task, C(c,k)/C(n,k), averaged over the tasks with at least k attempts. k=1
// equals pass@1; the drop at k=reps is reliability.
func passCaretK(byTask map[string][]runResult, reps int) []passKCell {
	if reps <= 0 {
		return nil
	}
	var cells []passKCell
	for k := 1; k <= reps; k++ {
		sum := 0.0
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
			sum += float64(combinations(c, k)) / float64(combinations(n, k))
			tasks++
		}
		if tasks == 0 {
			continue
		}
		cells = append(cells, passKCell{K: k, Tasks: tasks, Pass: sum / float64(tasks)})
	}
	return cells
}

// passCaretKFor recomputes one configuration's pass^k from the stored attempts,
// so a baseline written before the row existed gains it on -render.
func passCaretKFor(results []runResult, configuration string, reps int) []passKCell {
	byTask := make(map[string][]runResult)
	for _, result := range results {
		if result.Configuration != configuration {
			continue
		}
		byTask[result.Task] = append(byTask[result.Task], result)
	}
	return passCaretK(byTask, reps)
}

// anyPassCaretK reports whether any configuration has a pass^k row to print.
func anyPassCaretK(configs []configSummary) bool {
	for _, cfg := range configs {
		if len(cfg.PassCaretK) > 0 {
			return true
		}
	}
	return false
}

// passCaretKOf returns the pass^k estimate at k, if the row exists.
func passCaretKOf(cfg configSummary, k int) (float64, bool) {
	for _, cell := range cfg.PassCaretK {
		if cell.K == k {
			return cell.Pass, true
		}
	}
	return 0, false
}

// passCaretKDrops renders pass^1 → pass^k at k=reps for every configuration that
// has both rows, so the reliability drop is beside the numbers rather than
// derived by the reader.
func passCaretKDrops(configs []configSummary, reps int) []string {
	if reps < 2 {
		return nil
	}
	var out []string
	for _, cfg := range configs {
		one, okOne := passCaretKOf(cfg, 1)
		last, okLast := passCaretKOf(cfg, reps)
		if !okOne || !okLast {
			continue
		}
		out = append(out, fmt.Sprintf("`%s` %.0f%% → %.0f%% (−%.0fpp)", cfg.Name, one*100, last*100, (one-last)*100))
	}
	return out
}

// modelsOf lists the models a configuration's attempts ran on, sorted and
// deduplicated; a variant matrix can put one model per arm, and the report names
// which.
func modelsOf(results []runResult, configuration string) string {
	seen := make(map[string]bool)
	for _, result := range results {
		if result.Configuration == configuration && result.Model != "" {
			seen[result.Model] = true
		}
	}
	return strings.Join(sortedKeys(seen), ", ")
}

// totalTokens is the token spend of all non-killed attempts in a configuration,
// the cost axis of the frontier: a killed attempt's count is a prefix, not a
// measurement (issue #336).
func totalTokens(results []runResult, configuration string) int {
	total := 0
	for _, result := range results {
		if result.Configuration == configuration && !result.Killed {
			total += result.Tokens
		}
	}
	return total
}

// dominates reports whether a is at least as good as b on both axes and better on
// one: solve at least as many tasks for no more tokens.
func dominates(a, b configSummary) bool {
	if a.Solved < b.Solved || a.TotalTokens > b.TotalTokens {
		return false
	}
	return a.Solved > b.Solved || a.TotalTokens < b.TotalTokens
}

// printPareto writes the solve-versus-cost view: one row per configuration, the
// frontier marked, and the dominating partner named when there is one.
func printPareto(w io.Writer, report baselineReport) {
	if len(report.Configurations) < 2 {
		return
	}
	anyTokens := false
	for _, cfg := range report.Configurations {
		if cfg.TotalTokens > 0 {
			anyTokens = true
			break
		}
	}
	if !anyTokens {
		// A baseline written before the total was recorded has no cost axis yet;
		// the render backfills it from the attempts before this is called.
		return
	}
	type row struct {
		cfg      configSummary
		frontier bool
		by       []string
	}
	rows := make([]row, len(report.Configurations))
	for i, cfg := range report.Configurations {
		r := row{cfg: cfg, frontier: true}
		for j, other := range report.Configurations {
			if i == j {
				continue
			}
			if dominates(other, cfg) {
				r.frontier = false
				r.by = append(r.by, "`"+other.Name+"`")
			}
		}
		sort.Strings(r.by)
		rows[i] = r
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].cfg.Solved != rows[j].cfg.Solved {
			return rows[i].cfg.Solved > rows[j].cfg.Solved
		}
		if rows[i].cfg.TotalTokens != rows[j].cfg.TotalTokens {
			return rows[i].cfg.TotalTokens < rows[j].cfg.TotalTokens
		}
		return rows[i].cfg.Name < rows[j].cfg.Name
	})
	fmt.Fprintf(w, "\n## Solve versus cost\n\n")
	fmt.Fprintf(w, "A configuration is on the frontier when no other solves at least as many tasks for the same or fewer tokens. A point off the frontier is dominated by the one named beside it — the reading a reader had to do out of two tables before.\n\n")
	fmt.Fprintf(w, "| Configuration | Model | Solved | Total tokens | Tokens per solved task | Frontier |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		model := r.cfg.Model
		if model == "" {
			model = "—"
		}
		mark := "**yes**"
		if !r.frontier {
			mark = "no — dominated by " + strings.Join(r.by, ", ")
		}
		fmt.Fprintf(w, "| `%s` | %s | %d/%d | %d | %d | %s |\n",
			r.cfg.Name, model, r.cfg.Solved, r.cfg.TaskCount, r.cfg.TotalTokens, r.cfg.TokensPerSolved, mark)
	}
}
