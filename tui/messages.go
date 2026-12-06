package tui

import (
	"github.com/yusiwen/tinycode/tool"
	"github.com/yusiwen/tinycode/types"
)

// StreamMsg is sent from the agent goroutine to the TUI for each streaming delta.
type StreamMsg struct {
	RunID          uint64 // generation id of the producing run (0 in legacy tests)
	ReasoningDelta string
	TextDelta      string
}

// UsageMsg carries the token usage a provider reported for one LLM call. The
// agent emits it once per call that reported usage, in stream order: after that
// call's deltas, before the step boundary that follows them.
type UsageMsg struct {
	RunID uint64 // generation id of the producing run (0 in legacy tests)
	Usage types.Usage
}

// CostMsg carries what one LLM call cost, and where that number came from. The
// agent emits it once per call, in stream order, right after that call's
// UsageMsg. An unknown source is an event like any other: a call nobody could
// price has to be visible as such rather than silently counted as free.
type CostMsg struct {
	RunID uint64 // generation id of the producing run (0 in legacy tests)
	Event types.CostEvent
}

// RetryMsg says a provider request failed transiently and is about to be sent
// again. Without it a backoff is indistinguishable from a hang.
type RetryMsg struct {
	RunID       uint64 // generation id of the producing run (0 in legacy tests)
	Attempt     int    // the attempt about to be made, counting from 1
	MaxAttempts int
	Err         error
}

// FailoverMsg says a call is about to be sent to a different route because the
// previous one failed. It is separate from RetryMsg because it changes which
// account and which model the answer comes from, not just when it arrives
// (roadmap A5, S3).
type FailoverMsg struct {
	RunID uint64 // generation id of the producing run (0 in legacy tests)
	From  string // the route that failed
	To    string // the route about to be tried
	Err   error  // the failure that moved the call
}

// StreamDone is sent when the agent completes (final answer or error).
type StreamDone struct {
	RunID            uint64 // generation id of the producing run (0 in legacy tests)
	Content          string
	ReasoningContent string
	Error            error
	IsIntermediate   bool // true: more steps to follow, false: final response
	// Undelivered counts steering messages that arrived after the run's last
	// model call. They are kept for the next turn; the transcript says so
	// rather than leaving the "queued" status uncorrected (issue #422).
	Undelivered int
}

// ChatMsg is sent when the user submits input.
type ChatMsg struct {
	Text string
}

// goalRoundMsg is sent when the idle grace period has passed and the
// continuation driver may start a round. It is re-checked when it arrives: the
// user may have typed in the meantime, which wins.
type goalRoundMsg struct{}

// modeSwitchMsg is sent when the user presses Tab to switch modes.
type modeSwitchMsg struct{}

// chatMessage holds one message in the conversation view.
type chatMessage struct {
	Role    string // "user", "assistant"
	Content string
	// Steer marks a user message typed while a run was streaming and injected
	// at its next step boundary, rather than starting a new turn (issue #269).
	Steer            bool
	ReasoningContent string
	ReasoningFolded  bool
	ToolCalls        []ToolCallInfo // in-order tool calls during this message
	Streaming        bool
	Blocks           []ContentBlock
	TodoSnapshot     []tool.TodoItem // snapshot taken at StreamDone (for per-message TODO display)
	Banner           *welcomeInfo    // non-nil: render as the styled startup banner
	// Pinned mirrors types.Message.Pinned so the flag survives the session
	// file: persistSession rebuilds the stored messages from this transcript.
	Pinned bool
	// Images are the pictures attached to a user message. They ride the
	// message into the request and into the session file (roadmap D1).
	Images []types.Image
}

// ToolCallInfo records one tool invocation during a message.
type ToolCallInfo struct {
	Name string
	Arg  string // short summary, e.g. filename or key argument
}

// ToolCallMsg is sent when the agent invokes a tool.
type ToolCallMsg struct {
	RunID  uint64 // generation id of the producing run (0 in legacy tests)
	MsgIdx int    // assistant message index
	Name   string
	Arg    string
}

// ToolResultMsg is sent when the tool returns (used to track duration).
type ToolResultMsg struct {
	RunID  uint64
	MsgIdx int
	Name   string        // tool name, so TUI can react (e.g. mark todoDirty)
	AckCh  chan struct{} // non-nil for "todo" — agent blocks until render confirmed
}

// sessionTitleMsg carries the result of asynchronous session-title generation.
type sessionTitleMsg struct {
	Title string
}

// compressDoneMsg carries the outcome of a manual /compress. The summarizer
// runs as a command, off the event loop, so the frame keeps rendering and
// Ctrl+C can cancel the request while it is stalled.
type compressDoneMsg struct {
	compressed bool  // whether a.History was replaced
	remaining  int   // messages left in a.History
	err        error // summarizer error, context.Canceled when cancelled
}

// LSPDiagMsg carries a fresh LSP diagnostics snapshot to the TUI. The TUI
// produces it itself (see TuiModel.lspDiagCmd) from the lsp package's
// in-memory registry on update ticks and right after a tool result, so the
// status bar and /diagnostics stay current without blocking Update.
type LSPDiagMsg struct {
	FilePath string   // most recently updated file with errors ("" if none)
	Count    int      // total errors across all files
	Files    int      // number of files with errors
	Details  []string // one line per affected file, ordered by path
}

// TuiStatus indicates the current TUI state.
type TuiStatus int

const (
	StatusIdle TuiStatus = iota
	StatusStreaming
	StatusError
)
