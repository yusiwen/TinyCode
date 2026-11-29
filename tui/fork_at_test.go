package tui

import (
	"fmt"
	"strings"
	"testing"

	viewport "github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/types"
)

// seedForkParent writes a parent session of n user messages into dir, which is
// what /fork reads its messages from.
func seedForkParent(t *testing.T, dir, id string, n int) {
	t.Helper()
	s := session.New(id, dir)
	for i := 1; i <= n; i++ {
		s.Append(types.Message{Role: types.RoleUser, Content: fmt.Sprintf("message %d", i)})
	}
	if err := s.Flush(); err != nil {
		t.Fatalf("flush parent: %v", err)
	}
}

// TestForkAtAMessageKeepsTheFirstN pins /fork @n: the branch holds exactly the
// first n messages, the fork point is n, and the parent keeps everything.
func TestForkAtAMessageKeepsTheFirstN(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 5)
	m := newGoalTestTUI(t, dir, "parent")

	m.handleCommand("/fork @3 try")

	store := session.NewStore(dir)
	branch, err := store.Load("parent-try")
	if err != nil {
		t.Fatalf("the branch was not written: %v", err)
	}
	if len(branch.Messages) != 3 {
		t.Errorf("branch has %d messages, want the first 3", len(branch.Messages))
	}
	if branch.ForkAt != 3 {
		t.Errorf("fork_at = %d, want 3", branch.ForkAt)
	}
	if branch.ParentSessionID != "parent" {
		t.Errorf("parent_session = %q, want parent", branch.ParentSessionID)
	}
	if branch.Messages[2].Content != "message 3" {
		t.Errorf("the branch does not end at message 3: %+v", branch.Messages)
	}
	parent, err := store.Load("parent")
	if err != nil {
		t.Fatalf("load parent: %v", err)
	}
	if len(parent.Messages) != 5 {
		t.Errorf("the parent lost messages: %d, want 5", len(parent.Messages))
	}
	if m.currentBranch != "parent-try" {
		t.Errorf("the TUI is on %q, want the new branch", m.currentBranch)
	}
	if got := lastMessage(m); !strings.Contains(got, "forked at message 3") {
		t.Errorf("the confirmation does not name the fork point: %q", got)
	}
}

// TestForkAtTheLastMessageMatchesAPlainFork: @n at the end is the old command.
func TestForkAtTheLastMessageMatchesAPlainFork(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 5)
	m := newGoalTestTUI(t, dir, "parent")

	m.handleCommand("/fork @5")

	branch, err := session.NewStore(dir).Load("parent-branch-1")
	if err != nil {
		t.Fatalf("the branch was not written: %v", err)
	}
	if len(branch.Messages) != 5 || branch.ForkAt != 5 {
		t.Errorf("branch = %d messages at %d, want all 5", len(branch.Messages), branch.ForkAt)
	}
}

// TestForkAtRefusesAnUnusablePoint: a bad point is one line, no branch file, and
// no switch. Store.Fork clamps, which is right for an in-memory count and wrong
// for a number the user typed, so the command validates before it calls.
func TestForkAtRefusesAnUnusablePoint(t *testing.T) {
	for _, cmd := range []string{"/fork @0", "/fork @6", "/fork @x", "/fork @", "/fork @3 one two", "/fork ? @2"} {
		t.Run(cmd, func(t *testing.T) {
			dir := t.TempDir()
			seedForkParent(t, dir, "parent", 5)
			m := newGoalTestTUI(t, dir, "parent")

			m.handleCommand(cmd)

			if got := len(session.NewStore(dir).List()); got != 1 {
				t.Errorf("%s wrote a session file: %d sessions in the store", cmd, got)
			}
			if m.currentBranch != "parent" {
				t.Errorf("%s moved the TUI to %q", cmd, m.currentBranch)
			}
			last := lastMessage(m)
			if last == "" {
				t.Fatalf("%s printed nothing", cmd)
			}
			if strings.Contains(last, "Created branch") {
				t.Errorf("%s created a branch: %q", cmd, last)
			}
		})
	}
}

// TestForkPointsListEveryMessageOnce: /fork ? is the address, so it must print
// one line per message, numbered the way @n counts, and not fork.
func TestForkPointsListEveryMessageOnce(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 3)
	m := newGoalTestTUI(t, dir, "parent")

	m.handleCommand("/fork ?")

	last := lastMessage(m)
	if !strings.Contains(last, "the last 3 of 3 messages") {
		t.Errorf("the listing does not name its range:\n%s", last)
	}
	for i := 1; i <= 3; i++ {
		if got := strings.Count(last, fmt.Sprintf("message %d", i)); got != 1 {
			t.Errorf("message %d appears %d times in the listing:\n%s", i, got, last)
		}
	}
	if got := len(session.NewStore(dir).List()); got != 1 {
		t.Errorf("/fork ? wrote a session file: %d sessions", got)
	}
}

// TestForkPointsListOnlyTheNewest: a long conversation lists its tail, and the
// header says how much of it is shown.
func TestForkPointsListOnlyTheNewest(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 25)
	m := newGoalTestTUI(t, dir, "parent")

	m.handleCommand("/fork ?")

	last := lastMessage(m)
	if !strings.Contains(last, "the last 20 of 25 messages") {
		t.Errorf("the listing does not say it is truncated:\n%s", last)
	}
	if strings.Contains(last, "message 5\n") {
		t.Errorf("the listing shows a message older than the window:\n%s", last)
	}
	if !strings.Contains(last, "message 25") {
		t.Errorf("the listing lost the newest message:\n%s", last)
	}
}

// TestForkStillTakesABareNumberAsALabel: "/fork 5" meant the label 5 before @n
// existed, and a label cannot collide with @5 because "@" is not a legal label
// character.
func TestForkStillTakesABareNumberAsALabel(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 3)
	m := newGoalTestTUI(t, dir, "parent")

	m.handleCommand("/fork 3")

	if _, err := session.NewStore(dir).Load("parent-3"); err != nil {
		t.Fatalf("/fork 3 did not create the label branch parent-3: %v", err)
	}
}

// TestForkPointSurvivesTheCommandPalette is the regression guard for the path a
// person actually types: a lone "/" opens the palette, and the query then picks
// up arguments, which match no command. Enter used to be handed to the textarea
// as a newline instead of submitting, so "/fork @n" could never run at typing
// speed — the palette is closed and the line submitted instead.
func TestForkPointSurvivesTheCommandPalette(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 5)
	m := newGoalTestTUI(t, dir, "parent")

	runes := func(s string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	space := func() { m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}) }

	runes("/") // the lone slash that opens the palette
	runes("fork")
	space()
	runes("@2")
	space()
	runes("cp")
	if !m.cmdPalette {
		t.Fatal("the palette did not open; the test is not exercising the intercept")
	}

	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if m.cmdPalette {
		t.Error("the palette stayed open after Enter")
	}
	branch, err := session.NewStore(dir).Load("parent-cp")
	if err != nil {
		t.Fatalf("the command did not submit with the palette open: %v", err)
	}
	if len(branch.Messages) != 2 || branch.ForkAt != 2 {
		t.Errorf("branch = %d messages at %d, want the first 2", len(branch.Messages), branch.ForkAt)
	}
}

// TestAdoptingASessionRepaintsTheTranscript is the regression guard for the
// screen a fork or a /session switch leaves behind: adoptSession replaces every
// message, and the incremental renderer keeps clean rows, so the previous
// conversation stayed painted while the status bar already named the new one.
func TestAdoptingASessionRepaintsTheTranscript(t *testing.T) {
	dir := t.TempDir()
	seedForkParent(t, dir, "parent", 3)
	m := newGoalTestTUI(t, dir, "parent")
	m.ready = true
	m.width, m.height = 80, 24
	m.vp = viewport.New(80, 22)

	// Paint the parent's transcript first: the bug is that a repaint reuses it.
	if got := m.View(); !strings.Contains(got, "message 3") {
		t.Fatalf("the parent's transcript was not painted:\n%s", got)
	}

	branch := session.New("parent-try", dir)
	branch.Append(types.Message{Role: types.RoleUser, Content: "branch-only-line"})
	if err := branch.Flush(); err != nil {
		t.Fatalf("flush branch: %v", err)
	}
	m.adoptSession(branch)

	got := m.View()
	if !strings.Contains(got, "branch-only-line") {
		t.Errorf("the branch's message was not painted:\n%s", got)
	}
	if strings.Contains(got, "message 3") {
		t.Errorf("the previous transcript is still on screen after the switch:\n%s", got)
	}
}
