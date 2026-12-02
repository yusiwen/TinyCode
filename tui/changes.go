package tui

import (
	"fmt"
	"strings"

	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/tool"
)

// changesReport renders a change set for the transcript: one line per file,
// marked with who wrote it, and a note about what the checkpoint cannot see.
//
// The wording lives here rather than in `tool` so it is translated like every
// other line the interface draws; the change set itself stays data (issue #396).
func changesReport(changes tool.ChangeSet) string {
	if changes.Empty() {
		return i18n.T("No changes in the working tree.")
	}
	added, removed := changes.Totals()
	var b strings.Builder
	b.WriteString(i18n.T("%d file(s) changed, +%d/-%d — %d written by this run's tool calls, %d other.\n",
		len(changes.Files), added, removed, len(changes.Run()), len(changes.Other())))
	width := 0
	for _, file := range changes.Files {
		if len(file.Path) > width {
			width = len(file.Path)
		}
	}
	if width > 60 {
		width = 60
	}
	for _, file := range changes.Files {
		label := i18n.T("other")
		if file.ByRun {
			label = i18n.T("this run")
		}
		fmt.Fprintf(&b, "  %-2s  %-*s  +%d/-%d  %s\n", file.Status, width, file.Path, file.Added, file.Removed, label)
	}
	b.WriteString(i18n.T("A shell command can write files the checkpoint does not see; `git status` is the full truth."))
	return b.String()
}
