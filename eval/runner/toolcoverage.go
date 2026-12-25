package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// declaredTools is the built-in tool registry as CODEBASE.md's Complete Tool Name
// Registry names it — the population a corpus can reach. The runtime `mcp_*`
// family is a family rather than a tool and is not listed; calls to it show up
// as "outside the registry" if a corpus makes any. toolcoverage_test.go holds this
// list to the table so the two cannot drift apart.
var declaredTools = []string{
	"bash", "read_file", "write_file", "search_files", "edit", "apply_patch",
	"git_status", "git_diff", "git_commit", "run_tests", "git_branch", "git_log",
	"web_search", "web_extract", "web_extract_browser", "task", "task_collect",
	"todo", "goal", "sandbox_allow", "load_skill", "skill_manage",
	"lsp_definition", "lsp_references", "lsp_hover", "lsp_symbols",
}

// coverageRow is one tool's row in the matrix: the calls each configuration made.
type coverageRow struct {
	Tool      string
	Counts    []int
	Total     int
	Declared  bool
	FirstSeen int // registry position, so ties keep the registry's order
}

// coverageRows builds the matrix: every declared tool, every configuration's
// calls, and any tool a run called that is not in the registry (an MCP tool).
func coverageRows(configs []configSummary) ([]coverageRow, int) {
	declared := make(map[string]int, len(declaredTools))
	for i, name := range declaredTools {
		declared[name] = i
	}
	byTool := make(map[string]*coverageRow)
	rowFor := func(name string) *coverageRow {
		row := byTool[name]
		if row == nil {
			index, ok := declared[name]
			row = &coverageRow{Tool: name, Counts: make([]int, len(configs)), Declared: ok, FirstSeen: index}
			if !ok {
				row.FirstSeen = len(declaredTools)
			}
			byTool[name] = row
		}
		return row
	}
	for _, row := range []func(string) *coverageRow{rowFor} {
		for _, name := range declaredTools {
			row(name)
		}
	}
	for i, cfg := range configs {
		for tool, count := range cfg.Tools {
			row := rowFor(tool)
			row.Counts[i] += count
			row.Total += count
		}
	}
	rows := make([]coverageRow, 0, len(byTool))
	for _, row := range byTool {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		if rows[i].FirstSeen != rows[j].FirstSeen {
			return rows[i].FirstSeen < rows[j].FirstSeen
		}
		return rows[i].Tool < rows[j].Tool
	})
	return rows, len(declaredTools)
}

// printCoverage writes the coverage matrix: every declared tool on a row with
// its calls per configuration, zeros included, so a tool no configuration
// reached is named rather than omitted. A component a corpus never triggers
// cannot be ablated, and this table is where a reader sees which those are.
func printCoverage(w io.Writer, report baselineReport) {
	if len(report.Configurations) == 0 {
		return
	}
	rows, declaredCount := coverageRows(report.Configurations)
	if len(rows) == 0 {
		return
	}
	called := 0
	var neverCalled []string
	var outside []string
	for _, row := range rows {
		if row.Total > 0 {
			if row.Declared {
				called++
			}
		} else if row.Declared {
			neverCalled = append(neverCalled, "`"+row.Tool+"`")
		}
		if !row.Declared {
			outside = append(outside, "`"+row.Tool+"`")
		}
	}
	sort.Strings(neverCalled)

	fmt.Fprintf(w, "\n## What the corpus reaches\n\n")
	fmt.Fprintf(w, "Declared: %d built-in tools (`CODEBASE.md`'s registry; the runtime `mcp_*` family excluded). Called by at least one configuration: %d; ", declaredCount, called)
	unreached := declaredCount - called
	if unreached == 0 {
		fmt.Fprintf(w, "**never called: 0**.\n\n")
	} else {
		fmt.Fprintf(w, "**never called: %d**.\n\n", unreached)
	}
	fmt.Fprintf(w, "| Tool | %s | calls |\n| --- |", strings.Join(columnNames(report.Configurations), " | "))
	fmt.Fprintf(w, "%s\n", strings.Repeat(" --- |", len(report.Configurations)))
	for _, row := range rows {
		name := "`" + row.Tool + "`"
		if !row.Declared {
			name += " *(outside the registry)*"
		}
		fmt.Fprintf(w, "| %s |", name)
		for _, count := range row.Counts {
			if count == 0 {
				fmt.Fprintf(w, " — |")
				continue
			}
			fmt.Fprintf(w, " %d |", count)
		}
		fmt.Fprintf(w, " %d |\n", row.Total)
	}
	// The distinct row is the population the configuration actually exercised.
	fmt.Fprintf(w, "| **distinct** |")
	for _, cfg := range report.Configurations {
		seen := 0
		for _, row := range rows {
			if !row.Declared {
				continue
			}
			for i, c := range report.Configurations {
				if c.Name == cfg.Name && row.Counts[i] > 0 {
					seen++
				}
			}
		}
		fmt.Fprintf(w, " **%d** |", seen)
	}
	fmt.Fprintf(w, " **%d** |\n", countCalledDeclared(rows))
	if len(neverCalled) > 0 {
		fmt.Fprintf(w, "\nNever called: %s — a component no task triggers cannot be ablated: a zero delta over an unreached tool is not evidence, only an unmeasured one.\n", strings.Join(neverCalled, ", "))
	}
	if len(outside) > 0 {
		sort.Strings(outside)
		fmt.Fprintf(w, "\nCalled outside the registry (runtime MCP tools): %s.\n", strings.Join(outside, ", "))
	}
}

// countCalledDeclared counts declared tools called by at least one configuration.
func countCalledDeclared(rows []coverageRow) int {
	n := 0
	for _, row := range rows {
		if row.Declared && row.Total > 0 {
			n++
		}
	}
	return n
}
