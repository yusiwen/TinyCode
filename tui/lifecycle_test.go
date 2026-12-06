package tui

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
)

// newRunTestTUI builds a TUI whose agent uses the given mock provider.
func newRunTestTUI(provider *agent.MockProvider) *TuiModel {
	return NewTUI(agent.New(provider), &config.Config{}, agent.NewRegistry(),
		agent.NewProviderRegistry([]agent.ProviderRecord{
			{Name: "test", Provider: provider},
		}), tool.NewTodoStore(), nil)
}

// newResumeTestTUI builds a TUI that resumes the given session id.
func newResumeTestTUI(dir, resumeID string, withTool bool) *TuiModel {
	ag := agent.New(nil)
	if withTool {
		ag.AddTool(agent.Tool{Name: "noop", Description: "noop"})
	}
	provider := &agent.MockProvider{}
	return NewTUI(ag, &config.Config{SessionDir: dir}, agent.NewRegistry(),
		agent.NewProviderRegistry([]agent.ProviderRecord{
			{Name: "test", Provider: provider},
		}), tool.NewTodoStore(), nil, resumeID)
}

// drainUntilTerminal processes stream messages until the terminal StreamDone
// arrives, failing the test if that takes longer than the timeout.
func drainUntilTerminal(t *testing.T, m *TuiModel, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case msg := <-m.streamCh:
			m.Update(msg)
			if sd, ok := msg.(StreamDone); ok && !sd.IsIntermediate {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for terminal StreamDone")
		}
	}
}

// TestInterruptCancelsRunContext verifies that Ctrl+C cancels the running
// agent's context, that the status stays Streaming until the run reports
// completion, and that the run actually terminates.
func TestInterruptCancelsRunContext(t *testing.T) {
	started := make(chan struct{}, 1)
	var calls int32
	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		atomic.AddInt32(&calls, 1)
		started <- struct{}{}
		<-ctx.Done() // block until the run context is cancelled
		return nil, ctx.Err()
	}}
	m := newRunTestTUI(provider)

	if _, cmd := m.Update(ChatMsg{Text: "hello"}); cmd == nil {
		t.Fatal("expected a stream command after ChatMsg")
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("run never reached the provider")
	}
	if !m.runIsActive() {
		t.Fatal("expected runActive=true while the run is in flight")
	}

	// Interrupt.
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd != nil {
		t.Errorf("expected nil cmd on interrupt (copy/quit suppressed), got %v", cmd)
	}
	// Status must remain Streaming until the run reports completion.
	if m.status != StatusStreaming {
		t.Fatalf("expected StatusStreaming right after interrupt, got %v", m.status)
	}

	// The run must unwind and deliver a terminal StreamDone.
	drainUntilTerminal(t, m, 3*time.Second)

	if m.status != StatusIdle {
		t.Errorf("expected StatusIdle after the run completed, got %v", m.status)
	}
	if m.runIsActive() {
		t.Error("expected runActive=false after the run completed")
	}
	if m.curAssistant != nil {
		t.Error("expected curAssistant to be cleared after the terminal StreamDone")
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("expected exactly one provider call, got %d", got)
	}
	last := m.messages[len(m.messages)-1]
	if !strings.Contains(last.Content, "Interrupted") {
		t.Errorf("expected interrupted marker in last message, got %q", last.Content)
	}
}

// TestSecondSubmitSteersTheRun verifies that submitting again while a run is
// active never starts a second run: a raw ChatMsg stays refused, a plain line of
// text is queued for the run's next step, and a slash command is refused with
// its reason (issue #269).
func TestSecondSubmitSteersTheRun(t *testing.T) {
	started := make(chan struct{}, 1)
	var calls int32
	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		atomic.AddInt32(&calls, 1)
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	m := newRunTestTUI(provider)
	// A real geometry, so the frame assertions below are about the rendered
	// screen rather than about a model that never received a size.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	m.Update(ChatMsg{Text: "first"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("run never reached the provider")
	}
	msgCount := len(m.messages)

	// A raw second ChatMsg (e.g. a stale command) must be refused.
	if _, cmd := m.Update(ChatMsg{Text: "second"}); cmd != nil {
		t.Errorf("expected nil cmd for a refused second submit, got %v", cmd)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("expected one provider call, got %d (concurrent run started)", got)
	}
	if len(m.messages) != msgCount {
		t.Errorf("expected no new messages for a refused submit, got %d (was %d)", len(m.messages), msgCount)
	}

	// Enter with text now steers the run: the text leaves the box, joins the
	// transcript as a steering turn, and the run is told at its next step.
	// The status the raw ChatMsg refusal left behind is cleared first, so this
	// assertion is about the Enter path and cannot pass on the earlier message.
	m.statusMsg = ""
	m.input.SetValue("third")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("expected one provider call after Enter, got %d", got)
	}
	if len(m.messages) != msgCount+1 {
		t.Fatalf("expected one steering message after Enter, got %d (was %d)", len(m.messages), msgCount)
	}
	steer := m.messages[len(m.messages)-1]
	if steer.Role != "user" || !steer.Steer || steer.Content != "third" {
		t.Errorf("the steering turn = %+v, want a user message marked Steer with %q", steer, "third")
	}
	if got := m.input.Value(); got != "" {
		t.Errorf("the accepted text must leave the input box, got %q", got)
	}
	if want := i18n.T("⤵ steering queued for the next step"); m.statusMsg != want {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, want)
	}
	if frame := stripANSIView(m.View()); !strings.Contains(frame, i18n.T("> [steering] ")+"third") {
		t.Errorf("the frame does not show the steering turn:\n%s", frame)
	}

	// A slash command is not steering text: it stays in the box and the refusal
	// names its reason.
	m.statusMsg = ""
	m.input.SetValue("/exit")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.messages) != msgCount+1 {
		t.Errorf("a command submitted during a run became a message: %d (want %d)", len(m.messages), msgCount+1)
	}
	if got := m.input.Value(); got != "/exit" {
		t.Errorf("the refused command must stay in the input box, got %q", got)
	}
	if m.statusMsg != runInProgressStatus() {
		t.Errorf("the refusal must name its reason: statusMsg = %q, want %q", m.statusMsg, runInProgressStatus())
	}

	// Clean up: cancel and let the run finish so no goroutine leaks.
	m.cancelRun()
	drainUntilTerminal(t, m, 3*time.Second)
}

// TestSettledScreenMeansTheNextCommandLands pins the invariant the exit path in
// confine-bash-write.scenario rests on (issue #152): the status bar carries the
// run-in-flight indicator exactly while a run is streaming, and once that
// indicator is gone a submitted command is accepted instead of refused. The
// scenario waits for a settled screen before sending /exit on the strength of
// this, because waiting only for the final text landed the command inside the
// run and dropped it — the app then sat idle with "/exit" in the input row
// until the verdict wait timed out.
func TestSettledScreenMeansTheNextCommandLands(t *testing.T) {
	started := make(chan struct{}, 1)
	var calls int32
	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		atomic.AddInt32(&calls, 1)
		started <- struct{}{}
		if atomic.LoadInt32(&calls) == 1 {
			return &types.ChatResponse{Content: "first-answer"}, nil
		}
		return &types.ChatResponse{Content: "second-answer"}, nil
	}}
	m := newRunTestTUI(provider)
	// A real geometry, so the status-bar assertions read a rendered bar.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	m.Update(ChatMsg{Text: "first"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("run never reached the provider")
	}
	// Nothing has drained the stream channel yet, so the run is still in flight:
	// the bar must show it.
	if bar := stripANSIView(m.renderStatusBar()); !strings.Contains(bar, m.spinner.View()) {
		t.Errorf("the status bar does not show the run in flight: %q", bar)
	}

	// Let the run report completion. The terminal StreamDone clears runActive
	// before it clears the streaming status, so the settled screen below is
	// exactly the state in which a command is accepted.
	drainUntilTerminal(t, m, 3*time.Second)
	settled := stripANSIView(m.renderStatusBar())
	for _, frame := range m.spinner.Spinner.Frames {
		if strings.Contains(settled, frame) {
			t.Errorf("the settled screen still shows the run-in-flight frame %q: %q", frame, settled)
		}
	}

	// A command submitted on that settled screen must land: this is what the
	// scenario's /exit relies on.
	m.input.SetValue("second")
	_, enterCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if enterCmd == nil {
		t.Fatal("Enter did not submit the typed command on a settled screen")
	}
	m.Update(enterCmd())
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("Enter on a settled screen did not start a run: the command was refused")
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("expected a second provider call, got %d", got)
	}

	drainUntilTerminal(t, m, 3*time.Second)
}

// TestStreamDoneNilCurAssistantNoPanic verifies the nil curAssistant paths.
func TestStreamDoneNilCurAssistantNoPanic(t *testing.T) {
	m := streamModel()
	m.status = StatusStreaming
	m.curAssistant = nil

	m.Update(ToolCallMsg{Name: "bash", Arg: "ls"})
	m.Update(ToolResultMsg{Name: "bash"})
	m.Update(StreamDone{Content: "late text"})
	if m.status != StatusIdle {
		t.Errorf("expected StatusIdle after terminal StreamDone, got %v", m.status)
	}

	m.Update(StreamDone{Error: errTestFailure})
}

// errTestFailure is a non-cancellation error used by the nil-guard test.
var errTestFailure = &testError{"boom"}

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }

// TestSupersededRunMessagesIgnored verifies that output from a run that was
// replaced by a newer generation is dropped instead of corrupting state.
func TestSupersededRunMessagesIgnored(t *testing.T) {
	m := streamModel()
	m.messages = append(m.messages, chatMessage{Role: "assistant", Streaming: true})
	m.curAssistant = &m.messages[len(m.messages)-1]
	m.status = StatusStreaming
	// Simulate run 1 in flight, then run 2 taking over.
	m.runID = 1
	m.runActive = true
	m.runID = 2

	// Stale run 1 terminal message must not clear the new run's assistant.
	m.Update(StreamDone{RunID: 1, Content: "old"})
	if m.curAssistant == nil {
		t.Fatal("stale StreamDone cleared curAssistant")
	}
	if m.status != StatusStreaming {
		t.Errorf("stale StreamDone changed status to %v", m.status)
	}
	if m.curAssistant.Content != "" {
		t.Errorf("stale StreamDone wrote content %q", m.curAssistant.Content)
	}

	// Current run 2 terminal message is applied.
	m.Update(StreamDone{RunID: 2, Content: "new"})
	if m.curAssistant != nil {
		t.Error("current StreamDone should clear curAssistant")
	}
	if m.status != StatusIdle {
		t.Errorf("expected StatusIdle after current terminal StreamDone, got %v", m.status)
	}
	last := m.messages[len(m.messages)-1]
	if last.Streaming {
		t.Error("current StreamDone should clear Streaming")
	}
	if len(last.Blocks) == 0 {
		t.Error("expected current run content to be rendered into Blocks")
	}
}

// TestResumeSetsCurrentBranch verifies --resume records the active session.
func TestResumeSetsCurrentBranch(t *testing.T) {
	dir := t.TempDir()
	const id = "TUI-20260101-000000"
	s := session.New(id, dir)
	s.Append(types.Message{Role: "user", Content: "old message"})
	if err := s.Flush(); err != nil {
		t.Fatalf("flush session: %v", err)
	}

	m := newResumeTestTUI(dir, id, true)
	if m.currentBranch != id {
		t.Errorf("expected currentBranch=%q after resume, got %q", id, m.currentBranch)
	}
	foundBanner := false
	for _, cm := range m.messages {
		if strings.Contains(cm.Content, "Resumed session: "+id) {
			foundBanner = true
		}
	}
	if !foundBanner {
		t.Error("expected a 'Resumed session' confirmation on successful resume")
	}
}

// TestResumeFailureSurfacesError verifies a failed resume reports in the
// transcript and does not claim to have resumed.
func TestResumeFailureSurfacesError(t *testing.T) {
	dir := t.TempDir()
	m := newResumeTestTUI(dir, "does-not-exist", true)
	if m.currentBranch != "" {
		t.Errorf("expected empty currentBranch on failed resume, got %q", m.currentBranch)
	}
	sawError := false
	for _, cm := range m.messages {
		if strings.Contains(cm.Content, "Failed to resume session") {
			sawError = true
		}
		if strings.Contains(cm.Content, "Resumed session") {
			t.Errorf("must not report success on failed resume: %q", cm.Content)
		}
	}
	if !sawError {
		t.Error("expected the resume error to be surfaced in the transcript")
	}
}

// TestExitPersistsResumedSession verifies /exit rewrites the resumed session
// file instead of creating a duplicate TUI-<timestamp> session.
func TestExitPersistsResumedSession(t *testing.T) {
	dir := t.TempDir()
	const id = "TUI-20260101-000000"
	s := session.New(id, dir)
	s.Append(types.Message{Role: "user", Content: "old message"})
	if err := s.Flush(); err != nil {
		t.Fatalf("flush session: %v", err)
	}

	m := newResumeTestTUI(dir, id, false)
	m.messages = append(m.messages, chatMessage{Role: "user", Content: "new message"})

	_, cmd := m.handleCommand("/exit")
	if cmd == nil {
		t.Fatal("expected quit cmd for /exit")
	}

	loaded, err := session.Load(id, dir)
	if err != nil {
		t.Fatalf("load resumed session: %v", err)
	}
	sawNew := false
	for _, msg := range loaded.Messages {
		if msg.Content == "new message" {
			sawNew = true
		}
	}
	if !sawNew {
		t.Errorf("expected the resumed session file to be updated, messages: %+v", loaded.Messages)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read session dir: %v", err)
	}
	for _, e := range entries {
		// The advisory lock sibling is not a session (issue #408).
		if e.Name() != id+".json" && !strings.HasSuffix(e.Name(), ".lock") {
			t.Errorf("unexpected extra session file %q (session was duplicated)", e.Name())
		}
	}
}

// TestCtrlCQuitPersistsResumedSession verifies the double-Ctrl+C quit path
// also updates the resumed session instead of duplicating it.
func TestCtrlCQuitPersistsResumedSession(t *testing.T) {
	dir := t.TempDir()
	const id = "TUI-20260101-111111"
	s := session.New(id, dir)
	s.Append(types.Message{Role: "user", Content: "old message"})
	if err := s.Flush(); err != nil {
		t.Fatalf("flush session: %v", err)
	}

	m := newResumeTestTUI(dir, id, false)
	m.messages = append(m.messages, chatMessage{Role: "user", Content: "second message"})

	// First tap arms the quit confirmation; second tap persists and quits.
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd != nil {
		t.Fatalf("expected nil cmd on first Ctrl+C, got %v", cmd)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("expected quit cmd on second Ctrl+C")
	}

	loaded, err := session.Load(id, dir)
	if err != nil {
		t.Fatalf("load resumed session: %v", err)
	}
	sawNew := false
	for _, msg := range loaded.Messages {
		if msg.Content == "second message" {
			sawNew = true
		}
	}
	if !sawNew {
		t.Errorf("expected the resumed session file to be updated, messages: %+v", loaded.Messages)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read session dir: %v", err)
	}
	for _, e := range entries {
		// The advisory lock sibling is not a session (issue #408).
		if e.Name() != id+".json" && !strings.HasSuffix(e.Name(), ".lock") {
			t.Errorf("unexpected extra session file %q (session was duplicated)", e.Name())
		}
	}
}

// TestSessionTitleGenerationIsAsync verifies that session-title generation is
// deferred to the returned command and never blocks Update.
func TestSessionTitleGenerationIsAsync(t *testing.T) {
	var calls int32
	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		atomic.AddInt32(&calls, 1)
		return &types.ChatResponse{Content: "Async Title"}, nil
	}}
	m := newRunTestTUI(provider)
	m.messages = []chatMessage{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
	}

	cmd := m.generateSessionTitleCmd()
	if cmd == nil {
		t.Fatal("expected a title command")
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("title LLM call must not run synchronously during Update, got %d calls", got)
	}

	msg := cmd()
	st, ok := msg.(sessionTitleMsg)
	if !ok {
		t.Fatalf("expected sessionTitleMsg, got %T", msg)
	}
	if st.Title != "Async Title" {
		t.Errorf("expected 'Async Title', got %q", st.Title)
	}

	m.Update(st)
	if m.sessionTitle != "Async Title" {
		t.Errorf("expected sessionTitle to be applied, got %q", m.sessionTitle)
	}
}

// TestSessionTitleCmdTimeout verifies the background title call is bounded.
func TestSessionTitleCmdTimeout(t *testing.T) {
	old := sessionTitleTimeout
	sessionTitleTimeout = 50 * time.Millisecond
	defer func() { sessionTitleTimeout = old }()

	provider := &agent.MockProvider{ChatFunc: func(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	m := newRunTestTUI(provider)
	m.messages = []chatMessage{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
	}

	cmd := m.generateSessionTitleCmd()
	if cmd == nil {
		t.Fatal("expected a title command")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		st, ok := msg.(sessionTitleMsg)
		if !ok {
			t.Fatalf("expected sessionTitleMsg, got %T", msg)
		}
		if st.Title == "" {
			t.Error("expected a fallback title after the timeout")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("title command did not respect its timeout")
	}
}
