package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/yusiwen/tinycode/types"
)

// TestASteeredGoalRoundKeepsItsRoundCount: a steering turn is input inside the
// round, not a new run, so the round counter and the run's goal attribution do
// not move.
func TestASteeredGoalRoundKeepsItsRoundCount(t *testing.T) {
	zeroGrace(t)
	s := newSteerScenario()
	m := driverTestTUI(t, t.TempDir(), newSteerProvider(s))
	if _, err := m.goals.Create("the objective", 8); err != nil {
		t.Fatalf("create: %v", err)
	}

	m = fireRound(t, m, m.scheduleGoalRound())
	waitForFirstCall(t, s)
	pumpOne(t, m)

	m.input.SetValue("use the other file")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.goals.Snapshot().RoundsStarted; got != 1 {
		t.Errorf("rounds started = %d after steering, want 1", got)
	}
	if !m.currentRunIsGoal {
		t.Error("steering turned the goal round into a human run")
	}
	if !s.goalRound.Load() {
		t.Error("the provider's context was no longer marked as a goal round")
	}

	close(s.release)
	drainUntilTerminal(t, m, 5*time.Second)

	if got := m.goals.Snapshot().RoundsStarted; got != 1 {
		t.Errorf("rounds started = %d after the steered round, want 1", got)
	}
	req := <-s.requests
	found := false
	for _, msg := range req.Messages {
		if msg.Role == types.RoleUser && msg.Content == "use the other file" {
			found = true
		}
	}
	if !found {
		t.Error("the steered message did not reach the round's next request")
	}
}

// TestARoundStartsEvenWithADraft is the driver half of steering: a draft used to
// block an automatic round because a run refused input. Now the draft can be
// submitted into the round, so it no longer blocks the start (issue #269).
func TestARoundStartsEvenWithADraft(t *testing.T) {
	zeroGrace(t)
	m := driverTestTUI(t, t.TempDir(), answerProvider("done"))
	if _, err := m.goals.Create("the objective", 8); err != nil {
		t.Fatalf("create: %v", err)
	}
	m.input.SetValue("half a thought")
	if cmd := m.scheduleGoalRound(); cmd == nil {
		t.Fatal("a draft in the input box still blocks the round")
	}
	m = fireRound(t, m, m.scheduleGoalRound())
	if got := m.goals.Snapshot().RoundsStarted; got != 1 {
		t.Errorf("rounds started = %d, want 1", got)
	}
	drainUntilTerminal(t, m, 5*time.Second)
}
