package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/goal"
	"github.com/yusiwen/tinycode/hook"
	"github.com/yusiwen/tinycode/i18n"
	"github.com/yusiwen/tinycode/internal/notify"
	"github.com/yusiwen/tinycode/lsp"
	"github.com/yusiwen/tinycode/session"
	"github.com/yusiwen/tinycode/skill"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
	"os"
)

// runInProgressStatus is the one wording both refusals of a second concurrent
// run use: the raw ChatMsg path and the Enter key path must read alike, so the
// string lives here instead of being copied into each (issue #119).
func runInProgressStatus() string { return i18n.T("A run is already in progress") }

func (m *TuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseMsg:
		if !m.ready {
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelUp {
			m.vp.ScrollUp(3)
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown {
			m.vp.ScrollDown(3)
			return m, nil
		}
		if msg.Button == tea.MouseButtonLeft {
			contentLine := msg.Y + m.vp.YOffset
			contentCol := msg.X

			// Check button clicks (Press only)
			if msg.Action == tea.MouseActionPress {
				for _, btn := range m.activeButtons {
					if contentLine == btn.Line && contentCol >= btn.Col && contentCol <= btn.Col+btn.Width {
						btn.Action()
						return m, nil
					}
				}
			}

			// Character-level selection (new)
			switch msg.Action {
			case tea.MouseActionPress:
				// Clear any previous selection before starting a new one
				m.clearCharSelection()
				pos := posFromCoord(contentLine, contentCol, m.lineSrcs)
				if pos.Offset >= 0 {
					m.charSelStart = pos
					m.charSelEnd = pos
					m.charSelStartLine = contentLine
					m.charSelStartCol = contentCol
					m.charSelEndLine = contentLine
					m.charSelEndCol = contentCol
					m.selecting = true
				}
			case tea.MouseActionMotion:
				if m.selecting {
					pos := posFromCoord(contentLine, contentCol, m.lineSrcs)
					if pos.Offset >= 0 {
						m.charSelEnd = pos
						m.charSelEndLine = contentLine
						m.charSelEndCol = contentCol
					}
				}
			case tea.MouseActionRelease:
				m.selecting = false
			}

			// Legacy message-level selection (old path — kept for backward compat)
			idx := m.messageAtLine(contentLine)
			if idx < 0 {
				idx = 0
			}
			if idx >= len(m.messages) {
				idx = len(m.messages) - 1
			}
			switch msg.Action {
			case tea.MouseActionPress:
				m.mouseDrag = false
				m.selecting = true
				m.selectStart = idx
				m.selectEnd = idx
				roleStr := ""
				if idx >= 0 && idx < len(m.messages) {
					roleStr = m.messages[idx].Role
				}
				tlog.Debug("mouse.select", "press",
					"y", msg.Y, "contentLine", contentLine,
					"yOffset", m.vp.YOffset, "msgIdx", idx,
					"msgRole", roleStr)
			case tea.MouseActionMotion:
				if m.selecting {
					m.mouseDrag = true
					m.selectEnd = idx
					tlog.Debug("mouse.select", "drag",
						"y", msg.Y, "contentLine", contentLine,
						"msgIdx", idx, "range", fmt.Sprintf("[%d,%d]", m.selectStart, m.selectEnd))
				}
			case tea.MouseActionRelease:
				if !m.mouseDrag {
					// Click without drag: clear any previous selection
					m.clearCharSelection()
					m.selectStart = -1
					m.selectEnd = -1
					clickRole := ""
					if idx >= 0 && idx < len(m.messages) {
						clickRole = m.messages[idx].Role
					}
					tlog.Debug("mouse.select", "click",
						"y", msg.Y, "contentLine", contentLine,
						"msgIdx", idx, "msgRole", clickRole,
						"action", "cleared")
				} else {
					// Drag release: keep selection highlighted for copy
					tlog.Debug("mouse.select", "release",
						"y", msg.Y, "contentLine", contentLine,
						"msgIdx", idx, "range", fmt.Sprintf("[%d,%d]", m.selectStart, m.selectEnd))
				}
				m.selecting = false
			}
			return m, nil
		}
		return m, nil

	case tea.WindowSizeMsg:
		// A pty that was never given a window size reports 0x0, and an empty
		// layout has no valid geometry at all: keep every dimension at least
		// one cell (see minTerminalWidth) and never let the viewport or the
		// input box go negative. For any real terminal this is a no-op.
		m.width = max(msg.Width, minTerminalWidth)
		m.height = max(msg.Height, minTerminalHeight)
		viewportHeight := max(m.height-1-m.input.Height(), 0)
		if !m.ready {
			m.vp = viewport.New(m.width, viewportHeight)
			m.vp.YPosition = 0
			m.ready = true
		} else {
			m.vp.Width = m.width
			m.vp.Height = viewportHeight
		}
		m.input.SetWidth(max(m.width-4, 1))
		return m, nil

	case tea.KeyMsg:
		if m.selectingProvider {
			switch msg.Type {
			case tea.KeyUp:
				if m.providerCursor > 0 {
					m.providerCursor--
				}
			case tea.KeyDown:
				if m.providerCursor < m.provReg.Len()-1 {
					m.providerCursor++
				}
			case tea.KeyEnter:
				idx := m.providerCursor
				if idx >= 0 && idx < m.provReg.Len() {
					if err := m.provReg.SwitchTo(idx); err == nil {
						m.agent.Provider = m.provReg.Current()
						m.ShowStatus(m.provReg.CurrentName())
						// A pin outranks the session picker. Say so rather than
						// letting the switch look effective when it is not
						// (roadmap A5).
						if m.agent.Config != nil && m.agent.Config.Route != "" && m.agent.Config.Route != m.provReg.CurrentRoute() {
							m.ShowStatus(i18n.T("%s — agent %q keeps route %s",
								m.provReg.CurrentName(), m.agent.Config.Name, m.agent.Config.Route))
						}
					}
				}
				m.selectingProvider = false
				return m, nil
			case tea.KeyEscape, tea.KeyCtrlC:
				m.selectingProvider = false
				return m, nil
			}
			return m, nil
		}

		// Escape → exit history browsing
		// Command palette active → intercept before history
		if m.cmdPalette {
			cmds := m.filteredCmds()
			switch msg.Type {
			case tea.KeyUp:
				if m.cmdPaletteSel > 0 {
					m.cmdPaletteSel--
				}
				return m, nil
			case tea.KeyDown:
				if m.cmdPaletteSel < len(cmds)-1 {
					m.cmdPaletteSel++
				}
				return m, nil
			case tea.KeyEnter:
				if len(cmds) > 0 {
					cmd := cmds[m.cmdPaletteSel].Name
					m.cmdPalette = false
					m.cmdPaletteInput = ""
					m.cmdPaletteSel = 0
					m.input.SetValue(cmd)
					m.input.SetCursor(len(cmd))
					return m, nil
				}
				// A query that matches no command is a command with arguments:
				// close the palette and let this Enter submit the line through
				// the normal path below. Swallowing it inserted a newline
				// instead, so "/fork @1 half" typed at human speed could never
				// run (the "/" alone opens the palette; the space then leaves
				// nothing to select).
				m.cmdPalette = false
				m.cmdPaletteInput = ""
				m.cmdPaletteSel = 0
			case tea.KeyEscape, tea.KeyCtrlC:
				m.cmdPalette = false
				m.cmdPaletteInput = ""
				m.cmdPaletteSel = 0
				m.input.SetValue("")
				return m, nil
			default:
				// Typing — update textarea and sync filter
				m.input, _ = m.input.Update(msg)
				val := strings.TrimPrefix(strings.TrimLeft(m.input.Value(), "/"), " ")
				m.cmdPaletteInput = val
				m.cmdPaletteSel = 0
				if val == "" {
					m.cmdPalette = false
				}
				return m, nil
			}
		}

		// Dialog mode — intercept keyboard before normal input
		if m.dialogMode {
			return m.handleDialogKey(msg), nil
		}

		// Auto-show permission dialog when sandbox blocks a path
		if tool.HasPendingPermission() && !m.dialogMode {
			m.checkPermissionDialog()
			if m.dialogMode {
				// The key that revealed the dialog belongs to it, not to the
				// input box. A permission request blocks the loop, so nothing
				// may be queued behind it (issue #269).
				return m, nil
			}
		}

		// Escape → exit history browsing
		if msg.Type == tea.KeyEscape && m.historyPos >= 0 {
			m.historyPos = -1
			m.input.SetValue(m.historyDraft)
			return m, nil
		}

		// "/" on empty input → activate command palette
		if msg.Type == tea.KeyRunes && string(msg.Runes) == "/" && m.input.Value() == "" {
			m.cmdPalette = true
			m.cmdPaletteInput = ""
			m.cmdPaletteSel = 0
		}

		// Up/Down → browse input history
		if msg.Type == tea.KeyUp && len(m.inputHistory) > 0 {
			if m.historyPos < 0 {
				// Save draft before browsing
				m.historyDraft = m.input.Value()
				m.historyPos = len(m.inputHistory) - 1
			} else if m.historyPos > 0 {
				m.historyPos--
			}
			m.input.SetValue(m.inputHistory[m.historyPos])
			return m, nil
		}
		if msg.Type == tea.KeyDown {
			if m.historyPos >= 0 {
				if m.historyPos < len(m.inputHistory)-1 {
					m.historyPos++
					m.input.SetValue(m.inputHistory[m.historyPos])
				} else {
					// Back to draft
					m.historyPos = -1
					m.input.SetValue(m.historyDraft)
				}
				return m, nil
			}
			// Not browsing history — let Down pass through to textarea
		}

		// Tab → mode switch
		if msg.Type == tea.KeyTab {
			return m, func() tea.Msg { return modeSwitchMsg{} }
		}

		// Enter → submit
		if msg.Type == tea.KeyEnter && !msg.Alt {
			text := strings.TrimSpace(m.input.Value())
			// A compression owns Agent.History; submitting here would lose the
			// typed text to a refusal further down, so keep it in the input box.
			if m.compressIsActive() {
				m.ShowStatus(i18n.T("Cannot start a run: compression is in progress"))
				m.autoScroll()
				return m, nil
			}
			if text == "" {
				// Nothing to submit; the textarea handles the key.
			} else if m.status != StatusStreaming && !m.runIsActive() {
				return m.submitInput()
			} else if m.runIsActive() && !m.runAlreadyInterrupted() && !strings.HasPrefix(text, "/") {
				// A run is streaming: Enter steers it instead of being refused
				// (issue #269). The text only leaves the box once the run has
				// accepted it, so a run that ended between the check and the call
				// cannot silently swallow it.
				if m.agent != nil && m.agent.Steer(text) {
					m.queueSteer(text)
					return m, nil
				}
				m.ShowStatus(i18n.T("The run has ended; send the message again"))
				m.autoScroll()
				return m, nil
			} else if m.runIsActive() && m.runAlreadyInterrupted() {
				// The run is unwinding after Ctrl+C: a message queued now would
				// never reach the model.
				m.ShowStatus(i18n.T("⏹ Interrupting..."))
				m.autoScroll()
				return m, nil
			} else {
				// A slash command cannot become a steering message, and a run
				// that is not streaming but still owns the session refuses a
				// second one. The refusal is deliberate but must not be silent:
				// the text stays in the box and the status line says why
				// (issue #119).
				m.ShowStatus(runInProgressStatus())
				m.autoScroll()
				return m, nil
			}
		}

		// Ctrl+J → newline
		if msg.Type == tea.KeyCtrlJ {
			m.input.SetValue(m.input.Value() + "\n")
			m.adjustInputHeight()
			return m, nil
		}

		// Ctrl+C: copy (char or msg selection) | interrupt | double-tap quit
		if msg.Type == tea.KeyCtrlC {
			// Always clear stale selection state on Ctrl+C
			m.selecting = false
			// Character-level selection copy using CellGrid coordinates
			// Only copy if the selection spans at least one character (start != end)
			if m.charSelStart.Offset >= 0 && m.charSelEnd.Offset >= 0 && m.grid != nil &&
				(m.charSelStartLine != m.charSelEndLine || m.charSelStartCol != m.charSelEndCol) {
				text := m.grid.ExtractText(
					m.charSelStartLine, m.charSelStartCol,
					m.charSelEndLine, m.charSelEndCol,
				)
				if text != "" {
					text = strings.TrimSpace(text)
				}
				if text != "" {
					copyToClipboard(text)
					m.clearCharSelection()
					m.ShowStatus(i18n.T("✓ Copied"))
					m.autoScroll()
					return m, nil
				}
			}
			// Message-level selection copy (fallback)
			if sel := m.selectedMessages(); sel != "" {
				tlog.Debug("ctrl-c", "path", "msg", "select_start", m.selectStart, "select_end", m.selectEnd)
				copyToClipboard(sel)
				m.selectStart = -1
				m.selectEnd = -1
				m.ShowStatus(i18n.T("✓ Copied to clipboard"))
				m.autoScroll()
				return m, nil
			}
			// A compression in flight owns the summarizer request. Cancel it
			// here, before the quit confirmation below, so the first Ctrl+C
			// ends the wait instead of arming a quit.
			if m.compressIsActive() {
				m.cancelCompress()
				m.ShowStatus(i18n.T("⏹ Cancelling compression…"))
				m.autoScroll()
				return m, nil
			}
			if m.status == StatusStreaming {
				switch {
				case m.runAlreadyInterrupted():
					// Cancellation already requested; wait for the run to unwind.
					m.ShowStatus(i18n.T("⏹ Interrupting..."))
				case m.cancelRun():
					// A live run owns the status now: it flips back to Idle
					// only when its terminal StreamDone is processed.
					// Unblock any permission dialog the run is waiting on.
					tool.CancelPendingPermission()
					m.ShowStatus(i18n.T("⏹ Interrupted"))
				default:
					// No live run attached (state set directly): reset here.
					m.status = StatusIdle
					m.ShowStatus(i18n.T("⏹ Interrupted"))
				}
				m.autoScroll()
				return m, nil
			}
			if !m.quitConfirm {
				m.quitConfirm = true
				m.statusMsg = i18n.T("Press Ctrl+C again to quit")
				m.autoScroll()
				return m, nil
			}
			// Save the session and report its end before quitting.
			m.endSession()
			return m, tea.Quit
		}

		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		m.adjustInputHeight()
		return m, cmd

	case spinner.TickMsg:
		// Always advance spinner and keep tick pipeline alive
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		// Piggyback the diagnostics refresh on this periodic tick. The registry
		// read happens inside the returned command, never on the Update path.
		return m, tea.Batch(cmd, m.lspDiagCmd())

	case ChatMsg:
		images := m.takePendingImages()
		model, cmd, ok := m.beginAgentRunWithImages(msg.Text, 0, images)
		if !ok {
			// Refuse a second concurrent run: the previous run may still be
			// unwinding (e.g. right after an interrupt). A compression in flight
			// owns Agent.History and must not overlap the agent loop either.
			if m.compressIsActive() {
				m.ShowStatus(i18n.T("Cannot start a run: compression is in progress"))
			} else {
				m.ShowStatus(runInProgressStatus())
			}
			m.autoScroll()
			return m, nil
		}
		return model, cmd

	case goalRoundMsg:
		return m.startGoalRound()

	case ToolCallMsg:
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		count := 0
		if m.curAssistant != nil {
			m.curAssistant.ToolCalls = append(m.curAssistant.ToolCalls, ToolCallInfo{
				Name: msg.Name,
				Arg:  msg.Arg,
			})
			count = len(m.curAssistant.ToolCalls)
		}
		// One reported tool call counts, even if it cannot be attached to a
		// message (e.g. a late message after the assistant was finalized).
		m.sessionToolCalls++
		tlog.Debug("toolcall.msg", "name", msg.Name, "arg", msg.Arg, "count", count)
		m.autoScroll()
		return m, m.waitForStream()

	case ToolResultMsg:
		if m.isStaleRun(msg.RunID) {
			// Unblock a run that is waiting on the render ack even though its
			// output is no longer displayed.
			if msg.AckCh != nil {
				msg.AckCh <- struct{}{}
			}
			return m, m.waitForStream()
		}
		// If the completed tool was "todo", mark dirty and save the render
		// ack channel. The agent goroutine blocks on this channel; View()
		// signals it after the TODO is injected into the CellGrid.
		if msg.Name == "todo" {
			m.todoDirty = true
			m.renderAckCh = msg.AckCh
		}
		m.autoScroll()
		return m, tea.Batch(m.waitForStream(), m.lspDiagCmd())
	case LSPDiagMsg:
		m.diagTotal = msg.Count
		m.diagFiles = msg.Files
		if m.diagFiles == 0 && msg.Count > 0 {
			// Tolerate a legacy sender that only filled Count.
			m.diagFiles = 1
		}
		m.diagFile = msg.FilePath
		m.diagDetails = copyDiagDetails(msg.Details)
		m.autoScroll()
		return m, nil
	case StreamMsg:
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		if m.curAssistant == nil {
			return m, m.waitForStream()
		}
		// Approximate token accounting for the call in flight. The running total
		// is derived from the accumulated message text (like
		// agent.EstimateTokens) rather than the delta length, so
		// character-by-character streaming is counted too. A reported usage
		// replaces this estimate when the call ends (see UsageMsg).
		prevTokens := agent.EstimateTokens(m.curAssistant.Content) +
			agent.EstimateTokens(m.curAssistant.ReasoningContent)
		if msg.ReasoningDelta != "" {
			m.curAssistant.ReasoningContent += msg.ReasoningDelta
		}
		if msg.TextDelta != "" {
			m.curAssistant.Content += msg.TextDelta
		}
		curTokens := agent.EstimateTokens(m.curAssistant.Content) +
			agent.EstimateTokens(m.curAssistant.ReasoningContent)
		if curTokens > prevTokens {
			delta := curTokens - prevTokens
			m.sessionTokens += delta
			m.callTokens += delta
		}
		// Mark the streaming message as dirty so View() re-renders it
		if len(m.msgDirty) > 0 {
			m.msgDirty[len(m.msgDirty)-1] = true
		}
		m.autoScroll()
		return m, m.waitForStream()

	case UsageMsg:
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		// The provider's own number supersedes the estimate charged to the call
		// that just ended: take back what was estimated for it and add what was
		// reported. An endpoint that reports nothing sends no UsageMsg, so its
		// estimate stays in the counter — that is why this is a subtraction of
		// the call's own share rather than an assignment.
		m.sessionTokens += msg.Usage.TotalTokens - m.callTokens
		m.callTokens = 0
		// Cache hits are a subset of the prompt tokens already counted above, so
		// this accumulates the saving without changing the total (roadmap A4).
		m.sessionCached += msg.Usage.CachedPromptTokens
		m.autoScroll()
		return m, m.waitForStream()

	case RetryMsg:
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		m.ShowStatus(i18n.T("⟳ retrying (%d/%d): %v", msg.Attempt, msg.MaxAttempts, msg.Err))
		m.autoScroll()
		return m, m.waitForStream()

	case FailoverMsg:
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		m.ShowStatus(i18n.T("⇄ routing %s → %s: %v", msg.From, msg.To, msg.Err))
		m.autoScroll()
		return m, m.waitForStream()

	case CostMsg:
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		// One event per call, including the calls nobody could price: an unknown
		// cost is counted as unknown, never as zero.
		if msg.Event.Source == types.CostUnknown {
			m.unpricedCalls++
		} else {
			m.sessionCost = m.sessionCost.Add(msg.Event.Cost)
		}
		m.autoScroll()
		return m, m.waitForStream()

	case StreamDone:
		// Ignore output from a superseded run while a newer run is active.
		if m.isStaleRun(msg.RunID) {
			return m, m.waitForStream()
		}
		ca := m.curAssistant
		// Check if this is an intermediate step (more to come) or the final
		// response. An error always terminates the run, even when the message
		// carries tool calls from the step that failed.
		isIntermediate := msg.IsIntermediate || (msg.Error == nil && ca != nil && len(ca.ToolCalls) > 0)
		if msg.Error != nil {
			if ca != nil {
				if errors.Is(msg.Error, context.Canceled) {
					ca.Content = i18n.T("⏹ Interrupted")
				} else {
					ca.Content = i18n.T("Error: %v", msg.Error)
				}
				ca.Streaming = false
			}
			if errors.Is(msg.Error, context.Canceled) {
				m.ShowStatus(i18n.T("⏹ Interrupted"))
			}
		} else if msg.IsIntermediate {
			// Intermediate step: just finalize, don't set Blocks (no text response)
			if ca != nil {
				ca.Streaming = false
			}
		} else {
			if ca != nil {
				ca.Streaming = false
				// Mute if all tool calls are housekeeping. `todo` is the only
				// registered tool that qualifies: `memory` used to be listed here
				// but is not a tool (internal and unwired — see CODEBASE.md).
				housekeeping := map[string]bool{"todo": true}
				if len(ca.ToolCalls) > 0 {
					allHousekeeping := true
					for _, tc := range ca.ToolCalls {
						if !housekeeping[tc.Name] {
							allHousekeeping = false
							break
						}
					}
					if allHousekeeping {
						ca.ReasoningContent = ""
					}
				}
				if msg.Content != "" {
					ca.Blocks = parseMarkdown(msg.Content)
				}
			}
		}
		// Mark dirty so View() re-renders the message with [Copy] button
		if len(m.msgDirty) > 0 {
			m.msgDirty[len(m.msgDirty)-1] = true
		}
		// Mark todo dirty so CellGrid re-renders todo in-place
		m.todoDirty = true
		// Take TODO snapshot for this message (at StreamDone time)
		if ca != nil && m.todoStore != nil {
			ca.TodoSnapshot = m.todoStore.Read()
		}
		m.streamDoneNotified = false
		m.autoScroll()
		// If this is an intermediate step, prepare a new assistant message for
		// the next step and keep draining the stream.
		if isIntermediate {
			cur := chatMessage{Role: "assistant", Streaming: true}
			m.messages = append(m.messages, cur)
			m.curAssistant = &m.messages[len(m.messages)-1]
			m.callTokens = 0 // the next step's call starts with a clean estimate
			return m, m.waitForStream()
		}
		// Terminal step: the run has actually reported completion, so it is
		// now safe to leave the streaming state and accept new input.
		m.finishRun(msg.RunID)
		m.status = StatusIdle
		elapsed := time.Since(m.runStart)
		// What this run means for the goal is decided before the session is
		// written, so a pause or a blocker is durable at the same moment.
		goalNotice := m.settleGoalRound(msg.Error)
		// A run that wrote files says so, in one line: an invitation to
		// /changes and /commit, never a dialog and never a commit. The idle
		// continuation driver (roadmap D7) can finish a round with nobody
		// watching, and a prompt would stall it (roadmap C2).
		m.noteRunChanges(msg.Error)
		// A steering message that arrived after the last model call was accepted
		// but never seen by this run. The status line said "queued for the next
		// step"; correct that before the transcript is written, so the session
		// keeps the correction (issue #422).
		if msg.Undelivered > 0 {
			m.appendSystem(i18n.T("%d steering message(s) arrived after the last model call; they are kept for your next message.", msg.Undelivered))
		}
		// The session file is the durable log: a finished run — and whatever
		// it did to the goal — is written now, not only when the user quits.
		m.persistSession()
		m.curAssistant = nil
		if msg.Error != nil {
			// Do not spend an LLM call on a title after a failed or
			// interrupted run.
			return m, batch(notifyFinishedCmd(elapsed, i18n.T("run failed")), notifyGoalCmd(elapsed, goalNotice))
		}
		// Generate the session title off the event loop (async + timeout), and
		// give the continuation driver its chance to start another round.
		return m, batch(m.generateSessionTitleCmd(), notifyFinishedCmd(elapsed, i18n.T("run finished")), notifyGoalCmd(elapsed, goalNotice), m.scheduleGoalRound())

	case sessionTitleMsg:
		if msg.Title != "" && m.sessionTitle == "" {
			m.sessionTitle = msg.Title
		}
		return m, nil

	case testDoneMsg:
		switch {
		case msg.err != nil:
			m.appendSystem(i18n.T("[tests] %s", msg.err.Error()))
		default:
			m.appendSystem(i18n.T("[tests] %s", msg.report.String()))
		}
		return m, nil

	case compressDoneMsg:
		// The compression command reported back: History is settled again, so
		// the next run may start.
		m.finishCompress()
		switch {
		case errors.Is(msg.err, context.Canceled):
			m.ShowStatus(i18n.T("⏹ Compression cancelled — history unchanged (%d messages)", msg.remaining))
		case msg.err != nil:
			m.ShowStatus(i18n.T("Compression failed: %v", msg.err))
		case msg.compressed:
			m.ShowStatus(i18n.T("Compressed: %d messages remaining", msg.remaining))
		default:
			m.ShowStatus(i18n.T("No compression needed (%d messages, below threshold)", msg.remaining))
		}
		m.autoScroll()
		return m, nil

	case modeSwitchMsg:
		m.registry.Switch()
		m.agent.Config = m.registry.Current()
		m.modeName = m.registry.CurrentName()

		m.autoScroll()
		return m, nil
	}

	return m, nil
}

const maxInputHeight = 10

func (m *TuiModel) adjustInputHeight() {
	lines := m.input.LineCount()
	wanted := lines
	if wanted < 1 {
		wanted = 1
	}
	if wanted > maxInputHeight {
		wanted = maxInputHeight
	}
	if m.input.Height() != wanted {
		val := m.input.Value()
		m.input.SetHeight(wanted)
		m.input.SetValue(val)
		if m.ready {
			m.vp.Height = m.height - 1 - wanted
		}
	}
}

// messageAtLine returns the message index for a given content line number.
func (m *TuiModel) messageAtLine(contentLine int) int {
	if contentLine < 0 || len(m.messages) == 0 {
		return 0
	}
	termW := m.width - 6
	if termW < 20 {
		termW = 20
	}
	line := 0
	for i, msg := range m.messages {
		var n int
		switch msg.Role {
		case "user":
			n = 1
		case "system":
			n = 1
			if msg.Banner != nil {
				// The banner occupies one grid row per laid-out line, which
				// depends on the viewport width (the ASCII art may be dropped).
				w := m.vp.Width
				if w <= 0 {
					w = termW
				}
				n = len(renderWelcomeLines(*msg.Banner, w))
			}
		case "assistant":
			if msg.ReasoningContent != "" {
				n += visibleLines(msg.ReasoningContent, termW)
			}
			n += 1
			if msg.Content != "" && (m.curAssistant == nil || m.curAssistant.Content != "") {
				n += visibleLines(msg.Content, termW)
			}
		}
		tlog.Trace("mouse.select", "messageAtLine",
			"i", i, "role", msg.Role,
			"n", n, "line_start", line, "line_end", line+n-1,
			"width", m.width, "termW", termW,
			"contentLen", len(msg.Content), "reasoningLen", len(msg.ReasoningContent))
		if contentLine < line+n {
			return i
		}
		line += n
	}
	return -1
}

// visibleLines estimates terminal lines occupied, using lipgloss.Width
// to skip ANSI escape codes and handle wide chars (emoji, CJK).
func visibleLines(s string, termW int) int {
	if s == "" || termW < 1 {
		return 0
	}
	lines := 0
	for _, line := range strings.Split(s, "\n") {
		w := lipgloss.Width(line)
		if w == 0 {
			lines++
		} else {
			lines += (w + termW - 1) / termW
		}
	}
	if lines == 0 {
		lines = 1
	}
	return lines
}

func (m *TuiModel) isSelected(i int) bool {
	if m.selectStart < 0 {
		return false
	}
	start, end := m.selectStart, m.selectEnd
	if end < start {
		start, end = end, start
	}
	return i >= start && i <= end
}

func (m *TuiModel) selectedMessages() string {
	start, end := m.selectStart, m.selectEnd
	if start < 0 {
		return ""
	}
	if end < start {
		start, end = end, start
	}
	var b strings.Builder
	for i := start; i <= end && i < len(m.messages); i++ {
		if m.messages[i].Role == "assistant" {
			if m.messages[i].ReasoningContent != "" {
				b.WriteString(m.messages[i].ReasoningContent)
				b.WriteString("\n\n")
			}
		}
		content := m.messages[i].Content
		if m.messages[i].Role == "user" {
			content = "> " + content
		} else if m.messages[i].Role == "system" {
			content = "→ " + content
		}
		if content != "" {
			b.WriteString(content)
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// copyToClipboard writes text to the system clipboard via OSC 52 escape sequence.
func copyToClipboard(text string) {
	if text == "" {
		return
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	fmt.Printf("\033]52;c;%s\007", encoded)
}

// beginRun registers a new agent run and returns its context plus generation
// id. ok is false when a run is already active — or when a manual compression
// owns Agent.History — so the caller must not start another one.
func (m *TuiModel) beginRun() (context.Context, uint64, bool) {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if m.runActive || m.compressActive {
		return nil, m.runID, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	// The session id is seeded here, before the run, because only the TUI has
	// it: the checkpoint store uses it so /undo can tell this conversation's
	// last tool call from another one's in the same project. It may still be
	// empty — the id is minted when the session is first saved — and a call
	// recorded without one stays a candidate for any session (issue #234).
	ctx = types.WithToolCallScope(ctx, types.ToolCallScope{Session: m.currentBranch})
	m.runID++
	m.runActive = true
	m.runCancel = cancel
	m.runInterrupted = false
	m.runStart = time.Now()
	return ctx, m.runID, true
}

// finishRun marks the run with the given id as finished. A stale id (a
// superseded run) is ignored so it cannot clear a newer run's state.
func (m *TuiModel) finishRun(id uint64) {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if !m.runActive || m.runID != id {
		return
	}
	m.runActive = false
	m.runCancel = nil
	m.runInterrupted = false
}

// cancelRun cancels the active run's context. It reports whether a live run
// was actually cancelled.
func (m *TuiModel) cancelRun() bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if !m.runActive || m.runCancel == nil {
		return false
	}
	m.runCancel()
	m.runInterrupted = true
	return true
}

// runIsActive reports whether an agent run is currently in flight.
func (m *TuiModel) runIsActive() bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.runActive
}

// runAlreadyInterrupted reports whether the active run has been cancelled by
// the user and is still unwinding.
func (m *TuiModel) runAlreadyInterrupted() bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.runActive && m.runInterrupted
}

// isStaleRun reports whether a stream message belongs to a superseded run.
// While no run is active nothing is treated as stale, which keeps direct
// Update calls (tests, late messages after completion) working.
func (m *TuiModel) isStaleRun(id uint64) bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.runActive && id != m.runID
}

// runIsCurrent reports whether the given generation id still owns the model.
// The agent goroutine uses it to avoid injecting output after being superseded.
func (m *TuiModel) runIsCurrent(id uint64) bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.runActive && id == m.runID
}

// beginCompress registers a manual compression and returns the context its
// summarizer call must run under. ok is false when a run is active or another
// compression is already in flight: either one would touch Agent.History
// concurrently with the summary.
func (m *TuiModel) beginCompress() (context.Context, bool) {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if m.runActive || m.compressActive {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.compressActive = true
	m.compressCancel = cancel
	m.compressInterrupted = false
	return ctx, true
}

// finishCompress clears the compression lifecycle once its command reported
// back, which is what lets the next run start.
func (m *TuiModel) finishCompress() {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	m.compressActive = false
	m.compressCancel = nil
	m.compressInterrupted = false
}

// cancelCompress cancels an in-flight compression. It reports whether a live
// compression was cancelled, and is idempotent so a repeated Ctrl+C keeps
// showing the cancellation status instead of falling through to quit.
func (m *TuiModel) cancelCompress() bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if !m.compressActive || m.compressCancel == nil {
		return false
	}
	if !m.compressInterrupted {
		m.compressCancel()
		m.compressInterrupted = true
	}
	return true
}

// compressIsActive reports whether a manual compression is in flight.
func (m *TuiModel) compressIsActive() bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.compressActive
}

// compressCmd runs the manual compression off the event loop: the summarizer
// call gets the compression context (so Ctrl+C reaches a stalled request) and
// reports its outcome back as a message. Update stays the only place model
// state changes, and the command goroutine is the only reader of Agent.History
// while it runs, because no agent run can start until the compression is done.
func (m *TuiModel) compressCmd(ctx context.Context) tea.Cmd {
	ag := m.agent
	return func() tea.Msg {
		compressed, err := ag.CompressHistory(ctx)
		return compressDoneMsg{compressed: compressed, remaining: len(ag.History), err: err}
	}
}

// persistSession writes the conversation to disk. It reuses the resumed or
// forked session id when one is set, so quitting updates the current session
// instead of duplicating it; otherwise it mints a new TUI-<timestamp> id.
func (m *TuiModel) persistSession() {
	if m.SessionDir == "" || len(m.messages) == 0 {
		return
	}
	id := m.currentBranch
	if id == "" {
		id = "TUI-" + time.Now().Format("20060102-150405")
		m.currentBranch = id
	}
	var s *session.Session
	if existing, err := session.Load(id, m.SessionDir); err == nil {
		// Reuse the stored session so metadata such as AllowedPaths survives,
		// but rebuild the message list from the live transcript.
		s = existing
		s.Messages = nil
	} else {
		s = session.New(id, m.SessionDir)
	}
	s.Containment = tool.ContainmentInfo().String()
	if m.agent != nil {
		s.KeptPaths = append([]string(nil), m.agent.KeptPaths...)
	}
	for _, chatMsg := range m.messages {
		s.Append(types.Message{
			Role:             chatMsg.Role,
			Content:          chatMsg.Content,
			Steer:            chatMsg.Steer,
			ReasoningContent: chatMsg.ReasoningContent,
			Pinned:           chatMsg.Pinned,
			Images:           chatMsg.Images,
		})
	}
	if m.provReg != nil {
		// Two names, two purposes: ModelName is what the session list shows, and
		// ProviderName is the configuration route a resume can restore (roadmap
		// A5, issue #284).
		s.ModelName = m.provReg.Current().Name()
		s.ProviderName = m.provReg.CurrentRoute()
	}
	if m.sessionTitle != "" {
		s.Title = m.sessionTitle
	}
	// The task list is session state too, and this is the same safe point.
	if m.todoStore != nil {
		s.Todos = m.todoStore.Read()
	}
	// The goal is written with the transcript, from this goroutine only:
	// the service is in-memory, so one writer keeps the file consistent.
	if m.goals != nil {
		s.Goal = m.goals.Snapshot()
	}
	if err := s.Flush(); err != nil {
		tlog.Warn("tui.session", "flush_error", "err", err)
	}
}

// saveBranchSession persists the current branch's messages to disk.
func (m *TuiModel) saveBranchSession() {
	if m.currentBranch == "" {
		return
	}
	m.persistSession()
}

// autoScroll scrolls to bottom only if user is already at the bottom.
func (m *TuiModel) autoScroll() {
	if m.ready && m.vp.AtBottom() {
		m.vp.GotoBottom()
	}
}

// sessionTitleTimeout bounds the background title-generation LLM call.
// It is a variable so tests can shorten it.
var sessionTitleTimeout = 15 * time.Second

// notifyFinishedCmd announces a run that outlived the notification threshold. It
// is a tea.Cmd rather than an inline call because the desktop channel spawns a
// notifier: a process must never run on the event loop, where it would freeze the
// interface for as long as the notifier takes.
//
// Whether anything is emitted is internal/notify's decision — the threshold, the
// channel and "off" all live there, so this only supplies the elapsed time and the
// words.
func notifyFinishedCmd(elapsed time.Duration, what string) tea.Cmd {
	return func() tea.Msg {
		notify.Finished(elapsed, "TinyCode", what)
		return nil
	}
}

// notifyGoalCmd announces why a goal stopped, when it did. It returns nil for
// the common case (the goal is still running), because a nil command is what
// batch drops — and it goes through the same duration gate as any other
// completion: a two-second goal stays quiet.
func notifyGoalCmd(elapsed time.Duration, notice string) tea.Cmd {
	if notice == "" {
		return nil
	}
	return notifyFinishedCmd(elapsed, notice)
}

// generateSessionTitleCmd returns a command that derives a session title with
// the hidden "title" agent. The LLM call runs off the event loop with a
// timeout so a slow provider cannot freeze the TUI. The prompt is built and
// the fallback computed before returning, so the command goroutine never
// touches model state.
func (m *TuiModel) generateSessionTitleCmd() tea.Cmd {
	if m.agent == nil || m.agent.Provider == nil || m.registry == nil ||
		len(m.messages) < 2 || m.sessionTitle != "" {
		return nil
	}
	fallback := extractFirstUserMsg(m.messages)
	cfg, err := m.registry.Get("title")
	if err != nil {
		return func() tea.Msg { return sessionTitleMsg{Title: fallback} }
	}
	var b strings.Builder
	b.WriteString(cfg.SystemPrompt)
	b.WriteString("\n\nConversation so far:\n")
	for _, msg := range m.messages {
		content := msg.Content
		if len(content) > 200 {
			content = content[:200] + "..."
		}
		b.WriteString(fmt.Sprintf("%s: %s\n", msg.Role, content))
	}
	prompt := b.String()
	provider := m.agent.Provider
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), sessionTitleTimeout)
		defer cancel()
		resp, err := provider.Chat(ctx, types.ChatRequest{
			Messages: []types.Message{
				{Role: types.RoleUser, Content: prompt},
			},
		})
		if err != nil || resp == nil || resp.Content == "" {
			return sessionTitleMsg{Title: fallback}
		}
		title := strings.TrimSpace(resp.Content)
		if len(title) > 80 {
			title = title[:80]
		}
		return sessionTitleMsg{Title: title}
	}
}

// extractFirstUserMsg returns the first user message truncated for use as a title.
func extractFirstUserMsg(msgs []chatMessage) string {
	for _, msg := range msgs {
		if msg.Role == "user" && msg.Content != "" {
			text := strings.ReplaceAll(msg.Content, "\n", " ")
			if len(text) > 80 {
				text = text[:80] + "..."
			}
			return text
		}
	}
	return "untitled"
}

// submitInput handles user text input (slash commands or normal messages).
func (m *TuiModel) submitInput() (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.input.Value())
	if text == "" {
		return m, nil
	}
	// Save to input history (dedup last entry)
	if len(m.inputHistory) == 0 || m.inputHistory[len(m.inputHistory)-1] != text {
		m.inputHistory = append(m.inputHistory, text)
	}
	m.historyPos = -1
	m.historyDraft = ""
	m.lastInput = text
	m.input.Reset()
	if strings.HasPrefix(text, "/") {
		return m.handleCommand(text)
	}
	return m, func() tea.Msg { return ChatMsg{Text: text} }
}

// queueSteer records a message the run accepted for its next step. It is
// submitted like any other input — it joins the input history and leaves the
// box — but it does not start a turn: the run's assistant message is still
// streaming, so the steering turn is appended after it.
//
// Appending to m.messages can move the slice, and curAssistant points into it.
// The index is taken before the append and the pointer re-based afterwards, or
// the deltas that follow would land in the old array and never be rendered.
func (m *TuiModel) queueSteer(text string) {
	if len(m.inputHistory) == 0 || m.inputHistory[len(m.inputHistory)-1] != text {
		m.inputHistory = append(m.inputHistory, text)
	}
	m.historyPos = -1
	m.historyDraft = ""
	m.lastInput = text
	m.input.Reset()
	m.adjustInputHeight()

	cur := -1
	for i := range m.messages {
		if &m.messages[i] == m.curAssistant {
			cur = i
			break
		}
	}
	m.messages = append(m.messages, chatMessage{Role: "user", Content: text, Steer: true})
	if cur >= 0 {
		m.curAssistant = &m.messages[cur]
	}
	m.ShowStatus(i18n.T("⤵ steering queued for the next step"))
	m.autoScroll()
}

func (m *TuiModel) handleCommand(cmd string) (tea.Model, tea.Cmd) {
	// Extract base command (first word) for switch matching
	parts := strings.Fields(cmd)
	base := cmd
	if len(parts) > 0 {
		base = parts[0]
	}
	switch base {
	case "/exit", "/quit":
		m.endSession()
		return m, tea.Quit
	case "/compress":
		if m.agent == nil {
			m.ShowStatus(i18n.T("No agent available"))
			return m, nil
		}
		// `/compress preview` reads the history without replacing it. It is still
		// refused while a run is active: the run goroutine appends to that slice,
		// and reading it concurrently is a data race even when nothing is written.
		if strings.TrimSpace(strings.TrimPrefix(cmd, "/compress")) == "preview" {
			if m.runIsActive() {
				m.ShowStatus(i18n.T("Cannot preview: a run is in progress"))
				return m, nil
			}
			m.appendSystem(m.agent.CompressionPreview())
			return m, nil
		}
		// CompressHistory replaces a.History while the agent goroutine may be
		// appending to it, so it must never run concurrently with an active
		// run. Refusing while runIsActive() is sufficient: the run lifecycle
		// (beginRun/finishRun) clears runActive only when the agent goroutine
		// has delivered its terminal StreamDone, so once no run is active no
		// goroutine is touching History anymore.
		if m.runIsActive() {
			m.ShowStatus(i18n.T("Cannot compress: a run is in progress"))
			return m, nil
		}
		if m.agent.CompressionThreshold <= 0 {
			m.ShowStatus(i18n.T("Compression is disabled (CompressionThreshold=0)"))
			return m, nil
		}
		// The summarizer runs as a command rather than inline: on the Update
		// goroutine a stalled provider froze the whole interface, and the
		// cancel that would end it could never be delivered, because the only
		// goroutine that reads keys was the one blocked in the request.
		ctx, ok := m.beginCompress()
		if !ok {
			m.ShowStatus(i18n.T("Cannot compress: a compression is already in progress"))
			return m, nil
		}
		m.ShowStatus(i18n.T("Compressing history… (Ctrl+C to cancel)"))
		m.autoScroll()
		return m, m.compressCmd(ctx)

	case "/dialog":
		m.showDialog(i18n.T("Test dialog — choose an option:"), []string{i18n.T("Option One"), i18n.T("Option Two"), i18n.T("Option Three")}, func(sel string) {
			m.messages = append(m.messages, chatMessage{
				Role:    "system",
				Content: i18n.T("Dialog selected: %s", sel),
			})
		})
		return m, nil

	case "/image":
		return m.handleImage(cmd)

	case "/help":
		help := `Available commands and shortcuts:

Commands:
  /help          Show this help
  /exit, /quit   Exit TinyCode
  /plan          Switch to plan mode
  /build         Switch to build mode
  /compress      Manually trigger conversation compression
  /model         Switch provider/model
  /sessions      List saved sessions
  /session       List the branch forest, or switch to a session
  /fork [@n] [label]  Branch at message n (default: the newest), and switch to it
  /fork ?             List the fork points
  /compare <a> <b>  Compare two branches
  /verbose       Toggle verbose output
  /thinking      Toggle thinking display
  /skill         Load a skill's instructions (e.g. /skill code-review)
  /image <path>  Attach an image (png, jpeg, gif, webp) to your next message
  /theme         Switch theme (nord, default)
  /diagnostics   Show LSP diagnostics
  /changes       Show what changed since the last run
  /hooks         List the hooks configured in your own config
  /test          Run the project's test suite and show the result
  /commit <msg>  Commit the files this run wrote (/commit --all for everything)
  /push          Push the current branch to origin (never the default branch)
  /pr <title>    Open a pull request for the current branch (push first)
  /undo          Restore the files the last tool call wrote
  /goal          View the goal; /goal <objective>, edit, pause, resume, clear
  /remember      Store a fact for later sessions (/remember <label>: <fact>)
  /memory        List stored facts; /memory forget <id> deletes one
  /pin [n]       Keep the last n turns out of compression (default 1)
  /unpin [n]     Clear the pin on the last n pinned turns
  /drop [n]      Drop the last n turns from this context (default 1)
  /keep <path>   Keep a file's reads out of run compaction (/keep alone lists)
  /unkeep <path> Drop a kept path

Keyboard:
  Enter          Submit message
  Ctrl+J         New line (in textarea)
  Ctrl+C         Copy selected text / Interrupt streaming / Quit
  ↑ / ↓          Browse input history
  Esc            Exit history browsing
  Tab            Switch modes (when input is empty)

Mouse:
  Click + drag    Select text range
  [Copy] button   Copy assistant message to clipboard
  [−] / [+]      Expand/collapse reasoning block`
		m.messages = append(m.messages, chatMessage{Role: "system", Content: help})
		m.autoScroll()
	case "/verbose":
		m.agent.Verbose = !m.agent.Verbose
		s := "off"
		if m.agent.Verbose {
			s = "on"
		}
		m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Verbose mode %s", s)})
		m.autoScroll()
	case "/fork":
		if m.currentBranch == "" {
			m.appendSystem(i18n.T("No active session to fork. Start a conversation first."))
			return m, nil
		}
		at, label, list, err := parseForkArgs(strings.Fields(cmd)[1:])
		if err != nil {
			m.appendSystem(err.Error())
			return m, nil
		}
		if list {
			m.appendSystem(formatForkPoints(m.messages))
			return m, nil
		}
		forkAt := at
		if forkAt < 0 {
			forkAt = len(m.messages)
		}
		if forkAt > len(m.messages) {
			m.appendSystem(i18n.T("Fork point @%d is past the last message; this session has %d (/fork ? lists them).", forkAt, len(m.messages)))
			return m, nil
		}
		// Persist first: @n counts the transcript on screen, and Fork reads the
		// parent from disk, so a notice that was not written yet would be clamped
		// away and the branch would silently start earlier than asked.
		m.saveBranchSession()
		branch, err := m.sessionStore.Fork(m.currentBranch, forkAt, label)
		if err != nil {
			m.appendSystem(i18n.T("Fork error: %v", err))
			return m, nil
		}
		// The branch carries the shared prefix, the task list and the goal; its
		// goal arrives disarmed, because no file carries activation.
		m.adoptSession(branch)
		m.appendSystem(i18n.T("Created branch: %s (forked at message %d from %s)", branch.ID, branch.ForkAt, branch.ParentSessionID))
	case "/session":
		parts := strings.Fields(cmd)
		if len(parts) < 2 {
			// List the branch forest; a branch is drawn under the session it
			// forked from, and the current one is marked.
			m.messages = append(m.messages, chatMessage{Role: "system", Content: sessionTreeText(m.sessionStore, m.currentBranch)})
			m.autoScroll()
			return m, nil
		}
		// Switch to specified branch
		branchID := parts[1]
		branch, err := m.sessionStore.Load(branchID)
		if err != nil {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Session %q not found.", branchID)})
			m.autoScroll()
			return m, nil
		}
		// Save current session first
		if m.currentBranch != "" {
			m.saveBranchSession()
		}
		// Everything the session owns changes here: transcript, model context,
		// todos, goal and counters (issue #270).
		m.adoptSession(branch)
		m.messages = append(m.messages, chatMessage{
			Role:    "system",
			Content: i18n.T("Switched to session: %s (%d messages)", branch.ID, len(branch.Messages)),
		})
		m.autoScroll()
	case "/compare":
		parts := strings.Fields(cmd)
		if len(parts) < 3 {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Usage: /compare <session-a> <session-b>")})
			m.autoScroll()
			return m, nil
		}
		cmp, err := m.sessionStore.Compare(parts[1], parts[2])
		if err != nil {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Compare error: %v", err)})
			m.autoScroll()
			return m, nil
		}
		m.messages = append(m.messages, chatMessage{Role: "system", Content: FormatComparison(cmp)})
		m.autoScroll()
	case "/thinking":
		if m.config.ShowThinking == nil {
			v := false
			m.config.ShowThinking = &v
		}
		*m.config.ShowThinking = !*m.config.ShowThinking
		s := "off"
		if *m.config.ShowThinking {
			s = "on"
		}
		m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Thinking display %s", s)})
		m.autoScroll()
	case "/model":
		m.selectingProvider = true
		m.providerCursor = 0
	case "/sessions":
		infos := m.sessionStore.List()
		if len(infos) == 0 {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("No saved sessions.")})
		} else {
			var sb strings.Builder
			sb.WriteString(i18n.T("**%d saved sessions:**\n\n", len(infos)))
			sb.WriteString(i18n.T("| Title | ID | Messages | Model | Last active |\n"))
			sb.WriteString("|-------|-----|----------|-------|-------------|\n")
			for _, info := range infos {
				title := info.Title
				if title == "" {
					title = i18n.T("(no title)")
				}
				model := info.ModelName
				if model == "" {
					model = "?"
				}
				when := info.UpdatedAt.Format("2006-01-02 15:04")
				sb.WriteString(fmt.Sprintf("| %s | `%s` | %d | %s | %s |\n",
					title, info.ID, info.MessageCount, model, when))
			}
			sb.WriteString(i18n.T("\nUse `%s --resume <ID>` (CLI) to resume a session.", os.Args[0]))
			m.messages = append(m.messages, chatMessage{Role: "system", Content: sb.String()})
		}
		m.autoScroll()
		return m, nil
	case "/theme":
		parts := strings.Fields(cmd)
		if len(parts) < 2 {
			names := strings.Join(ThemeNames(), ", ")
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Available themes: %s. Use /theme <name> to switch.", names)})
			m.autoScroll()
			return m, nil
		}
		theme := LookupTheme(parts[1])
		if theme == nil {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Unknown theme %q. Available: %s", parts[1], strings.Join(ThemeNames(), ", "))})
			m.autoScroll()
			return m, nil
		}
		ApplyTheme(*theme)
		m.config.Theme = theme.Name
		if err := m.config.Save(); err != nil {
			tlog.Error("theme.save", "error", err)
		}
		m.MarkAllDirty()
		m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Switched to theme: %s", theme.Name)})
		m.autoScroll()
	case "/diagnostics":
		// Refresh from the in-memory registry (a map copy, never an LSP read)
		// so the listing is current even if the last tick has not landed yet.
		if m.diagSource != nil {
			m.applyDiagInfo(m.diagSource())
		}
		switch {
		case m.diagTotal > 0:
			m.messages = append(m.messages, chatMessage{Role: "system", Content: m.diagnosticsListing()})
			m.autoScroll()
		case !lsp.IsAvailable():
			m.ShowStatus(i18n.T("LSP not available (set lsp.enabled=true in config.json)"))
		default:
			m.ShowStatus(i18n.T("No LSP diagnostics."))
		}
		return m, nil
	case "/sandbox":
		m.messages = append(m.messages, chatMessage{Role: "system", Content: sandboxReport()})
		m.autoScroll()
		return m, nil
	case "/pr":
		m.handlePullRequest(cmd)
		return m, nil

	case "/push":
		m.handlePush(cmd)
		return m, nil

	case "/commit":
		m.handleCommit(cmd)
		return m, nil

	case "/test":
		if m.agent == nil || m.agent.Tests == nil {
			m.appendSystem(i18n.T("No test settings: the project's suite is discovered at start-up."))
			return m, nil
		}
		// The suite runs off the event loop (testDoneMsg), and it is refused while
		// a run is active: the run is writing the tree the tests would read.
		m.runMu.Lock()
		active := m.runActive
		m.runMu.Unlock()
		if active {
			m.ShowStatus(i18n.T("Cannot run tests: a run is in progress"))
			return m, nil
		}
		return m, m.testCmd()

	case "/hooks":
		if m.agent == nil || m.agent.Hooks == nil || m.agent.Hooks.Empty() {
			m.appendSystem(i18n.T(`No hooks configured. Declare them in ~/.tinycode/config.json:
  "hooks": {"post_tool_use": [{"command": "gofmt -w .", "match": "*.go"}]}
A project-local .tinycode/config.json cannot declare hooks.`))
			return m, nil
		}
		var b strings.Builder
		b.WriteString(i18n.T("Hooks (from your own config; a project-local file cannot declare them):"))
		for _, event := range hook.Events() {
			list := m.agent.Hooks.Hooks(event)
			if len(list) == 0 {
				continue
			}
			fmt.Fprintf(&b, "\n  %s:", event)
			for _, h := range list {
				match := h.Match
				if match == "" {
					match = "*"
				}
				fmt.Fprintf(&b, i18n.T("\n    [%s] %s (timeout %s)"), match, h.Command, h.Timeout)
			}
		}
		m.appendSystem(b.String())
		return m, nil

	case "/changes":
		if m.agent == nil {
			m.ShowStatus(i18n.T("No agent available"))
			return m, nil
		}
		changes, err := tool.RunChanges(context.Background(), m.currentBranch, m.runStart)
		if err != nil {
			m.appendSystem(i18n.T("Changes: %v", err))
			return m, nil
		}
		m.appendSystem(changesReport(changes))
		return m, nil

	case "/undo":
		// The files are listed in the transcript rather than in the dialog: a
		// dialog heading wraps but is meant to be one question, and a user
		// deciding whether to undo wants to read the paths more than once.
		call, ok, err := tool.LastCall(m.currentBranch)
		if err != nil {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Undo: %v", err)})
			m.autoScroll()
			return m, nil
		}
		if !ok {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Nothing to undo: no tool call of this session has an un-undone pre-image.")})
			m.autoScroll()
			return m, nil
		}
		paths := call.Paths()
		m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("The last tool call (%s) wrote %d file(s):\n  %s", call.Tool, len(paths), strings.Join(paths, "\n  "))})
		m.autoScroll()
		undoLabel := i18n.T("Undo")
		m.showDialog(i18n.T("Undo it, restoring those %d file(s)?", len(paths)), []string{undoLabel, i18n.T("Cancel")}, func(sel string) {
			if sel != undoLabel {
				m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Undo cancelled.")})
				m.autoScroll()
				return
			}
			restored, err := tool.RestoreCall(context.Background(), call)
			content := i18n.T("Undid the last tool call (%s). Restored:\n  %s", call.Tool, strings.Join(restored, "\n  "))
			if err != nil {
				// A partial restore has already changed the files it names, so
				// the error comes with the list rather than instead of it.
				content = i18n.T("Undo of the last tool call (%s) failed after restoring %d file(s):\n  %s\n%v",
					call.Tool, len(restored), strings.Join(restored, "\n  "), err)
			}
			m.messages = append(m.messages, chatMessage{Role: "system", Content: content})
			m.autoScroll()
		})
		return m, nil
	case "/goal":
		rest := strings.TrimSpace(strings.TrimPrefix(cmd, "/goal"))
		parsed, err := goal.ParseCommand(rest)
		if err != nil {
			m.appendSystem(err.Error())
			return m, nil
		}
		reply, err := m.applyGoal(parsed)
		if err != nil {
			m.appendSystem(err.Error())
			return m, nil
		}
		m.appendSystem(reply)
		// A goal the user just changed is written now; the next StreamDone or
		// quit would otherwise be the first chance to lose it.
		m.persistSession()
		// Creating or resuming a goal while the session is idle starts working
		// on it after the grace period; pausing or clearing schedules nothing.
		return m, m.scheduleGoalRound()
	case "/pin", "/unpin", "/drop", "/keep", "/unkeep":
		return m.handleContextCommand(cmd, base)
	case "/remember":
		m.handleRemember(strings.TrimSpace(strings.TrimPrefix(cmd, "/remember")))
		return m, nil
	case "/memory":
		m.handleMemory(strings.TrimSpace(strings.TrimPrefix(cmd, "/memory")))
		return m, nil
	case "/skill":
		parts := strings.Fields(cmd)
		skills := skill.Discover(".")
		if len(parts) < 2 {
			var b strings.Builder
			b.WriteString(i18n.T("Available skills (%d):\n", len(skills)))
			for _, s := range skills {
				label := ""
				if s.Builtin {
					label = i18n.T(" [builtin]")
				}
				b.WriteString(fmt.Sprintf("  %s — %s%s\n", s.Name, s.Description, label))
			}
			b.WriteString(i18n.T("\nUse /skill <name> to load, or the load_skill tool."))
			m.messages = append(m.messages, chatMessage{Role: "system", Content: b.String()})
			m.autoScroll()
			return m, nil
		}
		name := parts[1]
		var found *skill.Skill
		for i := range skills {
			if skills[i].Name == name {
				found = &skills[i]
				break
			}
		}
		if found == nil {
			m.ShowStatus(i18n.T("Skill not found: %s", name))
			return m, nil
		}
		// An explicit /skill command always shows the content. The
		// once-per-session dedup in LoadOnce exists to keep the load_skill
		// *tool* from re-injecting the same instructions into the model
		// context, not to hide content the user asked for again.
		content := skill.LoadContent(name, ".")
		if content == "" {
			content = found.Description
		}
		msg := i18n.T("Loaded skill: ") + name + "\n\n" + content
		m.messages = append(m.messages, chatMessage{
			Role:    "system",
			Content: msg,
		})
		m.autoScroll()
		return m, nil
	case "/plan":
		if err := m.registry.Set("plan"); err != nil {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Error: %v", err)})
			m.autoScroll()
			return m, nil
		}
		m.agent.Config = m.registry.Current()
		m.modeName = "plan"
		m.autoScroll()
	case "/build":
		if err := m.registry.Set("build"); err != nil {
			m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Error: %v", err)})
			m.autoScroll()
			return m, nil
		}
		m.agent.Config = m.registry.Current()
		m.modeName = "build"
		m.autoScroll()
	default:
		m.messages = append(m.messages, chatMessage{Role: "system", Content: i18n.T("Unknown command: %s", cmd)})
		m.autoScroll()
	}
	return m, nil
}

func (m *TuiModel) waitForStream() tea.Cmd {
	return func() tea.Msg {
		return <-m.streamCh
	}
}

func (m *TuiModel) runAgent(ctx context.Context, runID uint64, prompt string, goalRun *types.GoalRunInfo, images []types.Image) {
	// Two consumers read this: the goal tool, which decides what the run may
	// do, and the run record, which then says which goal the run served and
	// whether a human or the driver started it.
	if goalRun != nil {
		ctx = types.WithGoalRound(ctx, *goalRun)
	}
	m.agent.StreamCallbacks = &types.StreamCallbacks{
		OnReasoningDelta: func(text string) {
			m.streamCh <- StreamMsg{RunID: runID, ReasoningDelta: text}
		},
		OnTextDelta: func(text string) {
			m.streamCh <- StreamMsg{RunID: runID, TextDelta: text}
		},
		OnToolCall: func(name, arg string) {
			m.streamCh <- ToolCallMsg{RunID: runID, MsgIdx: -1, Name: name, Arg: arg}
		},
		OnToolResult: func(name string) {
			var ackCh chan struct{}
			if name == "todo" {
				ackCh = make(chan struct{}, 1)
			}
			m.streamCh <- ToolResultMsg{RunID: runID, MsgIdx: -1, Name: name, AckCh: ackCh}
			if ackCh != nil {
				<-ackCh // BLOCK until View() injects TODO into CellGrid
			}
		},
		OnStepDone: func() {
			m.streamCh <- StreamDone{RunID: runID, IsIntermediate: true}
		},
		OnUsage: func(usage types.Usage) {
			m.streamCh <- UsageMsg{RunID: runID, Usage: usage}
		},
		OnCost: func(event types.CostEvent) {
			m.streamCh <- CostMsg{RunID: runID, Event: event}
		},
		OnRetry: func(attempt, maxAttempts int, err error) {
			m.streamCh <- RetryMsg{RunID: runID, Attempt: attempt, MaxAttempts: maxAttempts, Err: err}
		},
		OnFailover: func(from, to string, err error) {
			m.streamCh <- FailoverMsg{RunID: runID, From: from, To: to, Err: err}
		},
	}
	// The outcome, not only the answer: it carries how many steering messages
	// arrived after the last model call, which the terminal handler reports
	// (issue #422).
	res, err := m.agent.RunWithOutcome(ctx, prompt, images)
	m.agent.StreamCallbacks = nil
	if !m.runIsCurrent(runID) {
		// The run was superseded (or already finalized): do not inject output
		// that would corrupt the newer run's transcript.
		return
	}
	m.streamCh <- StreamDone{
		RunID:       runID,
		Content:     res.Answer,
		Undelivered: res.Undelivered,
		Error:       err,
	}
}

// appendSystem adds one line of interface text to the transcript.
//
// It is not dialogue: the resumed-history rebuild skips "system" entries, so a
// command's output never becomes a turn the model reads. persistSession keeps it
// for display, which is why a resumed session still shows what the user ran.
// handlePullRequest opens a pull request for the current branch, after naming the
// branch and the base in the confirmation dialog. A branch with no upstream, or
// commits the remote does not have, is refused by the tool before any external
// call — the dialog is about consent, not about re-checking.
func (m *TuiModel) handlePullRequest(cmd string) {
	title := strings.TrimSpace(strings.TrimPrefix(cmd, "/pr"))
	m.runMu.Lock()
	active := m.runActive
	m.runMu.Unlock()
	if active {
		m.ShowStatus(i18n.T("Cannot open a pull request: a run is in progress"))
		return
	}
	if title == "" {
		m.appendSystem(i18n.T("usage: /pr <title> — opens a pull request for the current branch (push first)"))
		return
	}
	ctx := context.Background()
	branch, err := tool.CurrentBranch(ctx)
	if err != nil {
		m.appendSystem(i18n.T("Pull request: %v", err))
		return
	}
	base := tool.DefaultBranch(ctx)
	if base == "" {
		base = "main"
	}
	if def := tool.DefaultBranch(ctx); def != "" && branch == def {
		m.appendSystem(i18n.T("Pull request refused: %s is the default branch. Create a branch first.", branch))
		return
	}
	createLabel := i18n.T("Create")
	m.showDialog(i18n.T("Open a pull request from %s into %s?", branch, base), []string{createLabel, i18n.T("Cancel")}, func(sel string) {
		if sel != createLabel {
			m.appendSystem(i18n.T("Pull request cancelled."))
			return
		}
		out, err := tool.OpenPullRequest(context.Background(), tool.PullRequestOptions{Title: title})
		if err != nil {
			m.appendSystem(i18n.T("Pull request failed: %v", err))
			return
		}
		m.appendSystem(out)
	})
}

// handlePush is the remote half of C2: it names the branch, asks once, and runs
// the push. It refuses while a run is active — a run is writing the tree, and a
// push in the middle of it would publish a half-finished commit — and it never
// pushes the default branch (that refusal lives in the tool, so it cannot be
// bypassed here).
func (m *TuiModel) handlePush(cmd string) {
	force := strings.Contains(cmd, "--force")
	m.runMu.Lock()
	active := m.runActive
	m.runMu.Unlock()
	if active {
		m.ShowStatus(i18n.T("Cannot push: a run is in progress"))
		return
	}
	ctx := context.Background()
	branch, err := tool.CurrentBranch(ctx)
	if err != nil {
		m.appendSystem(i18n.T("Push: %v", err))
		return
	}
	if def := tool.DefaultBranch(ctx); def != "" && branch == def {
		m.appendSystem(i18n.T("Push refused: %s is the default branch. Create a branch first (/push never publishes the default branch).", branch))
		return
	}
	question := i18n.T("Push %s to origin?", branch)
	if force {
		question = i18n.T("Force-push %s to origin (--force-with-lease)?", branch)
	}
	pushLabel := i18n.T("Push")
	m.showDialog(question, []string{pushLabel, i18n.T("Cancel")}, func(sel string) {
		if sel != pushLabel {
			m.appendSystem(i18n.T("Push cancelled."))
			return
		}
		out, err := tool.PushBranch(context.Background(), force)
		if err != nil {
			m.appendSystem(i18n.T("Push failed: %v", err))
			return
		}
		m.appendSystem(out)
	})
}

// handleCommit is the commit half of the C2 loop: it stages what this run wrote
// (or, with --all, the whole working tree), shows exactly which paths those are,
// and asks once before running git.
//
// The stage is scoped by default because `git add -A` would take the user's
// unrelated work with it — the one failure mode a loop like this must not have.
func (m *TuiModel) handleCommit(cmd string) {
	if m.agent == nil {
		m.ShowStatus(i18n.T("No agent available"))
		return
	}
	rest := strings.TrimSpace(strings.TrimPrefix(cmd, "/commit"))
	all := rest == "--all" || strings.HasPrefix(rest, "--all ")
	if all {
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "--all"))
	}
	if rest == "" {
		m.appendSystem(i18n.T("usage: /commit <message> — stages the files this run's tool calls wrote; /commit --all <message> stages the whole working tree"))
		return
	}

	var paths []string
	what := i18n.T("the whole working tree")
	if !all {
		changes, err := tool.RunChanges(context.Background(), m.currentBranch, m.runStart)
		if err != nil {
			m.appendSystem(i18n.T("Commit: %v", err))
			return
		}
		for _, file := range changes.Run() {
			paths = append(paths, file.Path)
		}
		if len(paths) == 0 {
			m.appendSystem(i18n.T("Nothing this run's tool calls wrote; /commit --all <message> stages the whole working tree."))
			return
		}
		what = i18n.T("%d file(s) this run wrote", len(paths))
		m.appendSystem(i18n.T("Staging %d file(s):\n  %s", len(paths), strings.Join(paths, "\n  ")))
	} else {
		m.appendSystem(i18n.T("--all stages every working-tree change, including ones this run did not make."))
	}

	prompt := i18n.T("Commit %s?", what)
	commitLabel := i18n.T("Commit")
	m.showDialog(prompt, []string{commitLabel, i18n.T("Cancel")}, func(sel string) {
		if sel != commitLabel {
			m.appendSystem(i18n.T("Commit cancelled."))
			return
		}
		out, err := tool.CommitChanges(context.Background(), rest, paths)
		if err != nil {
			m.appendSystem(i18n.T("Commit failed: %v", err))
			return
		}
		m.appendSystem(out)
	})
}

// noteRunChanges appends one line when this run's tool calls wrote files. It
// reports the run group only: a hand edit or a shell write is not this run's
// work to announce, and /changes shows the whole tree for a reader who asks.
func (m *TuiModel) noteRunChanges(runErr error) {
	if runErr != nil || m.agent == nil {
		return
	}
	changes, err := tool.RunChanges(context.Background(), m.currentBranch, m.runStart)
	if err != nil {
		return // no git, or not a repository: silence beats an error line here
	}
	run := changes.Run()
	if len(run) == 0 {
		return
	}
	added, removed := 0, 0
	for _, file := range run {
		added += file.Added
		removed += file.Removed
	}
	m.appendSystem(i18n.T("This run's tool calls changed %d file(s), +%d/-%d — /changes for the whole tree, /commit <message> to land them.",
		len(run), added, removed))
}

// endSession is the last thing every exit path does: save the transcript, then
// fire the session_end hooks (roadmap C4). The runner guards the once-per-process
// part, so a second exit path cannot run the hooks twice.
func (m *TuiModel) endSession() {
	m.persistSession()
	if m.agent != nil && m.agent.Hooks != nil {
		if fired := m.agent.Hooks.FireSessionEnd(m.currentBranch); fired.Err != nil {
			m.appendSystem(i18n.T("session_end hook failed: %v", fired.Err))
		}
	}
}

func (m *TuiModel) appendSystem(text string) {
	m.messages = append(m.messages, chatMessage{Role: "system", Content: text})
	m.autoScroll()
}

// applyGoal performs one parsed /goal command and returns the text to show.
//
// The service owns the rules (which phase may move where, the round cap, the
// revision fence); this method only maps a command onto it and renders the
// result. A refusal is returned as an error, unchanged, so the user reads the
// reason the domain gave.
func (m *TuiModel) applyGoal(parsed goal.Command) (string, error) {
	if m.goals == nil {
		return "", errors.New(i18n.T("no goal service is attached"))
	}
	switch parsed.Action {
	case goal.ActionShow:
		return goal.Describe(m.goals.Snapshot(), m.goals.Armed()), nil
	case goal.ActionCreate:
		created, err := m.goals.Create(parsed.Objective, 0)
		if err != nil {
			return "", err
		}
		return goal.Describe(created, m.goals.Armed()), nil
	case goal.ActionClear:
		m.goals.Clear()
		return goal.Describe(nil, false), nil
	}

	// Every other action applies to the current goal. An absent goal is not
	// special-cased here: the service answers no-goal, which keeps one wording.
	var ref goal.Ref
	if current := m.goals.Snapshot(); current != nil {
		ref = current.Ref()
	}
	var (
		updated *goal.Goal
		err     error
	)
	switch parsed.Action {
	case goal.ActionEdit:
		updated, err = m.goals.Edit(ref, parsed.Objective)
	case goal.ActionPause:
		updated, err = m.goals.Pause(ref)
	case goal.ActionResume:
		updated, err = m.goals.Resume(ref)
	default:
		return "", fmt.Errorf("%s", i18n.T("unknown goal action %q", parsed.Action))
	}
	if err != nil {
		return "", err
	}
	return goal.Describe(updated, m.goals.Armed()), nil
}
