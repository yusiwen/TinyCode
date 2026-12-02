package tui

import (
	"strings"
	"testing"

	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/tool"
)

// TestSandboxReportStatesTheCheckpointBoundary is the half a user has to be able
// to read: what is captured, and — the part that would otherwise be assumed —
// what is not. The sentences used to live in `tool`; they moved here with the
// numbers they quote (issue #396).
func TestSandboxReportStatesTheCheckpointBoundary(t *testing.T) {
	report := sandboxReport()
	if !strings.Contains(report, tool.CheckpointRoot()) {
		t.Errorf("the report does not name the store:\n%s", report)
	}
	for _, want := range []string{"checkpoints:", "call(s) kept", "still undoable", "not captured:", "bash"} {
		if !strings.Contains(report, want) {
			t.Errorf("the report does not mention %q:\n%s", want, report)
		}
	}
}

// TestSandboxReportInChinese is the point of #396: the checkpoint block used to
// be English prose pasted into a translated screen.
func TestSandboxReportInChinese(t *testing.T) {
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(i18n.English) })

	report := sandboxReport()
	for _, want := range []string{"检查点：", "仍可撤销", "未捕获"} {
		if !strings.Contains(report, want) {
			t.Errorf("the Chinese report is missing %q:\n%s", want, report)
		}
	}
	for _, unwanted := range []string{"checkpoints:", "not captured:"} {
		if strings.Contains(report, unwanted) {
			t.Errorf("the Chinese report still contains the English %q:\n%s", unwanted, report)
		}
	}
}

// changesFixture is one change per group, with a path long enough to make the
// column alignment observable.
func changesFixture() tool.ChangeSet {
	return tool.ChangeSet{Files: []tool.FileChange{
		{Path: "a.go", Status: "M", Added: 2, Removed: 1, ByRun: true},
		{Path: "longer/path.txt", Status: "??", Added: 3, Removed: 0},
	}}
}

// TestChangesReportKeepsItsEnglishWording: moving the renderer must not change a
// byte of what the transcript shows in English.
func TestChangesReportKeepsItsEnglishWording(t *testing.T) {
	want := "2 file(s) changed, +5/-1 — 1 written by this run's tool calls, 1 other.\n" +
		"  M   a.go             +2/-1  this run\n" +
		"  ??  longer/path.txt  +3/-0  other\n" +
		"A shell command can write files the checkpoint does not see; `git status` is the full truth."
	if got := changesReport(changesFixture()); got != want {
		t.Errorf("report =\n%s\nwant\n%s", got, want)
	}
	if got, want := changesReport(tool.ChangeSet{}), "No changes in the working tree."; got != want {
		t.Errorf("empty report = %q, want %q", got, want)
	}
}

func TestChangesReportInChinese(t *testing.T) {
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(i18n.English) })

	report := changesReport(changesFixture())
	for _, want := range []string{"个文件有改动", "本次运行", "其他", "git status` 才是全貌"} {
		if !strings.Contains(report, want) {
			t.Errorf("the Chinese report is missing %q:\n%s", want, report)
		}
	}
	// The data is not prose: status codes and paths survive translation.
	for _, want := range []string{"M", "a.go", "longer/path.txt"} {
		if !strings.Contains(report, want) {
			t.Errorf("the Chinese report lost the data %q:\n%s", want, report)
		}
	}
	if got, want := changesReport(tool.ChangeSet{}), "工作树没有变化。"; got != want {
		t.Errorf("empty report = %q, want %q", got, want)
	}
}
