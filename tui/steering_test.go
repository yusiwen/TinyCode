package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
)

// steerScenario is a two-step provider a steering test can stop in the middle
// of: the first call streams a delta, waits for the test to steer, streams one
// more delta, then returns a tool call so the run reaches a real step boundary.
type steerScenario struct {
	firstCall chan struct{}
	release   chan struct{}
	requests  chan types.ChatRequest
	calls     atomic.Int32
	goalRound atomic.Bool
}

func newSteerProvider(s *steerScenario) *agent.MockProvider {
	return &agent.MockProvider{ChatFunc: func(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		s.goalRound.Store(types.InGoalRound(ctx))
		if s.calls.Add(1) == 1 {
			req.StreamCallbacks.OnTextDelta("part one")
			close(s.firstCall)
			<-s.release
			req.StreamCallbacks.OnTextDelta(" and more")
			return &types.ChatResponse{ToolCalls: []types.ToolCall{
				{ID: "call-1", Name: "probe", Arguments: "{}"},
			}}, nil
		}
		s.requests <- req
		return &types.ChatResponse{Content: "final answer"}, nil
	}}
}

func newSteerScenario() *steerScenario {
	return &steerScenario{
		firstCall: make(chan struct{}),
		release:   make(chan struct{}),
		requests:  make(chan types.ChatRequest, 2),
	}
}

// waitForFirstCall blocks until the run is inside its first provider request,
// failing the test if that never happens.
func waitForFirstCall(t *testing.T, s *steerScenario) {
	t.Helper()
	select {
	case <-s.firstCall:
	case <-time.After(3 * time.Second):
		t.Fatal("the run never reached the provider")
	}
}

// pumpOne processes exactly one stream message, so a test can act between two
// deltas of the same provider call.
func pumpOne(t *testing.T, m *TuiModel) tea.Msg {
	t.Helper()
	select {
	case msg := <-m.streamCh:
		m.Update(msg)
		return msg
	case <-time.After(3 * time.Second):
		t.Fatal("no stream message arrived")
		return nil
	}
}

// TestSteeringKeepsTheStreamingMessageAndReachesTheNextRequest drives the whole
// seam through Update: Enter during a run appends a steering turn, the
// assistant message keeps streaming into the same slot, and the provider's next
// request carries the text after the step's tool result (issue #269).
func TestSteeringKeepsTheStreamingMessageAndReachesTheNextRequest(t *testing.T) {
	s := newSteerScenario()
	m := newRunTestTUI(newSteerProvider(s))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	m.Update(ChatMsg{Text: "start"})
	waitForFirstCall(t, s)
	// The first delta is rendered before the steer, so the continuity assertion
	// below is about this message rather than about text that had not arrived.
	pumpOne(t, m)

	m.input.SetValue("sharp turn")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if got := m.input.Value(); got != "" {
		t.Fatalf("the accepted steering text is still in the input box: %q", got)
	}
	if len(m.messages) < 3 {
		t.Fatalf("the transcript has %d messages after steering, want at least 3", len(m.messages))
	}
	steer := m.messages[len(m.messages)-1]
	if steer.Role != "user" || !steer.Steer || steer.Content != "sharp turn" {
		t.Fatalf("the steering turn = %+v, want a user message marked Steer", steer)
	}
	if got := m.messages[len(m.messages)-2]; got.Role != "assistant" {
		t.Errorf("the steering turn is not after the streaming message: %+v", got)
	}
	if m.curAssistant == nil || m.curAssistant != &m.messages[len(m.messages)-2] {
		t.Fatal("curAssistant does not point at the streaming message after the append")
	}

	close(s.release)
	drainUntilTerminal(t, m, 5*time.Second)

	// The assistant message kept receiving deltas after the steering turn was
	// appended: a stale curAssistant would have written them into the old array.
	streamed := false
	for _, msg := range m.messages {
		if msg.Role == "assistant" && msg.Content == "part one and more" {
			streamed = true
		}
	}
	if !streamed {
		t.Errorf("no assistant message carries both deltas: %+v", m.messages)
	}
	last := m.messages[len(m.messages)-1]
	if last.Role != "assistant" || len(last.Blocks) == 0 {
		t.Errorf("the run's final answer is not the last message: %+v", last)
	}
	steerIdx := -1
	for i, msg := range m.messages {
		if msg.Steer {
			steerIdx = i
		}
	}
	if steerIdx < 0 || steerIdx >= len(m.messages)-1 {
		t.Fatalf("the steering turn does not precede the final answer; messages = %+v", m.messages)
	}
	frame := stripANSIView(m.View())
	if !strings.Contains(frame, i18n.T("> [steering] ")+"sharp turn") {
		t.Error("the frame does not show the steering turn")
	}
	if !strings.Contains(frame, "final answer") {
		t.Error("the frame does not show the final answer")
	}

	req := <-s.requests
	if len(req.Messages) < 2 {
		t.Fatalf("the next request carries %d messages", len(req.Messages))
	}
	tail := req.Messages[len(req.Messages)-2:]
	if tail[0].Role != types.RoleTool {
		t.Errorf("the message before the steer is %+v, want the tool result", tail[0])
	}
	if tail[1].Role != types.RoleUser || tail[1].Content != "sharp turn" {
		t.Errorf("the steered message = %+v, want user %q", tail[1], "sharp turn")
	}
}

// TestTheRunAnswersASteerDuringItsFinalAnswer: a single-call run used to close
// as soon as its answer arrived, so a steer typed while the answer streamed was
// only kept for the next turn. The run now answers it in a new step, and the
// transcript shows the two answers with the steering turn between them
// (issue #424).
func TestTheRunAnswersASteerDuringItsFinalAnswer(t *testing.T) {
	firstCall := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	provider := &agent.MockProvider{ChatFunc: func(_ context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		if calls.Add(1) == 1 {
			req.StreamCallbacks.OnTextDelta("answer one")
			close(firstCall)
			<-release
			return &types.ChatResponse{Content: "answer one"}, nil
		}
		req.StreamCallbacks.OnTextDelta("answer two")
		return &types.ChatResponse{Content: "answer two"}, nil
	}}
	m := newRunTestTUI(provider)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(ChatMsg{Text: "start"})
	select {
	case <-firstCall:
	case <-time.After(3 * time.Second):
		t.Fatal("the run never reached the provider")
	}
	pumpOne(t, m)

	m.input.SetValue("follow up")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	close(release)
	drainUntilTerminal(t, m, 5*time.Second)

	if got := calls.Load(); got != 2 {
		t.Errorf("provider calls = %d, want the continuation call", got)
	}
	if len(m.messages) != 4 {
		t.Fatalf("the transcript has %d messages, want 4: %+v", len(m.messages), m.messages)
	}
	if m.messages[1].Content != "answer one" || m.messages[1].Streaming {
		t.Errorf("message 1 = %+v, want the finalized first answer", m.messages[1])
	}
	if !m.messages[2].Steer || m.messages[2].Content != "follow up" {
		t.Errorf("message 2 = %+v, want the steering turn", m.messages[2])
	}
	if m.messages[3].Content != "answer two" {
		t.Errorf("message 3 = %+v, want the continuation's answer", m.messages[3])
	}
	for _, msg := range m.messages {
		if msg.Role == "system" && strings.Contains(msg.Content, "arrived after the last model call") {
			t.Errorf("a delivered steer was reported as undelivered: %+v", msg)
		}
	}
	if m.status != StatusIdle {
		t.Errorf("status = %v, want idle", m.status)
	}
}

// TestSteeringIsRefusedWhileACompressionRuns keeps the one remaining refusal
// path: a compression owns Agent.History, so the text stays in the box with the
// existing wording.
func TestSteeringIsRefusedWhileACompressionRuns(t *testing.T) {
	m := newRunTestTUI(&agent.MockProvider{})
	m.compressActive = true
	m.input.SetValue("not yet")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if got := m.input.Value(); got != "not yet" {
		t.Errorf("the refused text must stay in the input box, got %q", got)
	}
	if want := i18n.T("Cannot start a run: compression is in progress"); m.statusMsg != want {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, want)
	}
	if len(m.messages) != 0 {
		t.Errorf("a refused steer appended %d messages", len(m.messages))
	}
}

// TestADialogBlocksSteering: the loop is blocked on the dialog, so Enter belongs
// to it and must not queue text behind it.
func TestADialogBlocksSteering(t *testing.T) {
	m := newRunTestTUI(&agent.MockProvider{})
	m.showDialog("Choose", []string{i18n.T("Cancel")}, func(string) {})
	m.input.SetValue("not now")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if got := m.input.Value(); got != "not now" {
		t.Errorf("the text changed while the dialog was open: %q", got)
	}
	for _, msg := range m.messages {
		if msg.Steer {
			t.Fatalf("Enter inside a dialog queued a steering turn: %+v", msg)
		}
	}
}

// TestSteeringAfterTheRunEndedKeepsTheText: the run can finish between the
// status check and the agent call. The text must not disappear into a queue
// nobody will drain.
func TestSteeringAfterTheRunEndedKeepsTheText(t *testing.T) {
	m := newRunTestTUI(&agent.MockProvider{})
	// A run owns the session in the model's state, but the agent has none: this
	// is the window the refusal is for.
	m.runActive = true
	m.status = StatusStreaming
	m.input.SetValue("too late")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if got := m.input.Value(); got != "too late" {
		t.Errorf("the refused text must stay in the input box, got %q", got)
	}
	if want := i18n.T("The run has ended; send the message again"); m.statusMsg != want {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, want)
	}
}

// lateSteerStore queues one steer while the turn is being written, which is the
// last moment a message can arrive: the loop has already checked for a pending
// steer, so this one misses the run.
type lateSteerStore struct {
	steer func()
}

func (s *lateSteerStore) Append(types.Message) error { return nil }

func (s *lateSteerStore) Flush() error {
	if s.steer != nil {
		steer := s.steer
		s.steer = nil
		steer()
	}
	return nil
}

// TestALateSteerIsReportedAndKept: a message that arrives after the last
// delivery check is accepted but never seen by this run, so the terminal
// transcript has to say so instead of leaving the "queued" status standing
// (issue #422).
func TestALateSteerIsReportedAndKept(t *testing.T) {
	dir := t.TempDir()
	provider := &agent.MockProvider{ChatFunc: func(_ context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: "one answer"}, nil
	}}
	m := NewTUI(agent.New(provider), &config.Config{SessionDir: dir}, agent.NewRegistry(),
		agent.NewProviderRegistry([]agent.ProviderRecord{{Name: "test", Provider: provider}}),
		tool.NewTodoStore(), nil)
	m.agent.SessionStore = &lateSteerStore{steer: func() {
		if !m.agent.Steer("too late") {
			t.Error("a steer while the turn was being written was refused")
		}
	}}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(ChatMsg{Text: "start"})
	drainUntilTerminal(t, m, 5*time.Second)

	want := i18n.T("%d steering message(s) arrived after the last model call; they are kept for your next message.", 1)
	found := false
	for _, msg := range m.messages {
		if msg.Role == "system" && strings.Contains(msg.Content, want) {
			found = true
		}
	}
	if !found {
		t.Errorf("the transcript does not report the undelivered steer:\n%+v", m.messages)
	}

	// The correction is part of the session, not only of this screen.
	id := m.currentBranch
	if id == "" {
		t.Fatal("the session was not written")
	}
	resumed := newResumeTestTUI(dir, id, false)
	found = false
	for _, msg := range resumed.messages {
		if msg.Role == "system" && strings.Contains(msg.Content, want) {
			found = true
		}
	}
	if !found {
		t.Error("the correction is missing from the resumed transcript")
	}
}

// TestASteeringTurnSurvivesResume: the transcript marker is part of the session
// file, so a resumed conversation still shows which turn was injected.
func TestASteeringTurnSurvivesResume(t *testing.T) {
	dir := t.TempDir()
	m := driverTestTUI(t, dir, answerProvider("done"))
	m.messages = []chatMessage{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "working"},
		{Role: "user", Content: "sharper", Steer: true},
		{Role: "assistant", Content: "done"},
	}
	m.persistSession()
	id := m.currentBranch
	if id == "" {
		t.Fatal("the session was not written")
	}

	resumed := newResumeTestTUI(dir, id, false)
	found := false
	for _, msg := range resumed.messages {
		if msg.Content != "sharper" {
			continue
		}
		found = true
		if !msg.Steer {
			t.Errorf("the resumed steering turn lost its marker: %+v", msg)
		}
	}
	if !found {
		t.Error("the resumed transcript is missing the steering turn")
	}
}
