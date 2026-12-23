package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yusiwen/tinycode/hook"
	"github.com/yusiwen/tinycode/tlog"
	"github.com/yusiwen/tinycode/types"
	"github.com/yusiwen/tinycode/verify"
)

// Agent is the core ReAct loop.
type Agent struct {
	Config *AgentConfig // agent mode config (plan/build/subagent)

	Provider LLMProvider
	// Resolver names the provider a route on Config refers to. Nil means the
	// agent never routes: every call goes to Provider. A route is resolved at
	// call time so a session-wide provider switch does not have to rebuild the
	// agents that use it (roadmap A5).
	Resolver   RouteResolver
	Tools      []Tool
	Memory     types.MemoryStore
	MemoryMode int // 0=none, 1=auto, 2=on-demand
	// MemoryRecallLimit is how many facts the recall step injects; zero means
	// DefaultMemoryRecallLimit. It comes from memory.recall_limit.
	MemoryRecallLimit int
	// KeptPaths name files whose tool reads survive the compaction of a run
	// (roadmap B5, S4). Set before a run; the TUI persists the list with the
	// session so a resume keeps the rule.
	KeptPaths []string
	// Hooks runs the user's configured commands at the tool and run boundaries
	// (roadmap C4). Nil means none were configured, and every call site treats
	// that way rather than guarding twice.
	Hooks *hook.Runner
	// Tests is the project's suite and its bounds (roadmap C5). Nil means the
	// loop never runs it.
	Tests *verify.Settings
	// TestAfterWrite runs the suite after a successful write tool call and
	// appends the summary to that call's result. Off unless test.auto_after_write
	// says otherwise: it spends the project's time on every write.
	TestAfterWrite bool
	// runID names the run in progress, minted at its start. It is the identity
	// the delegate registries key on: Run alone restarts per agent, so two agents
	// in one process would share it (roadmap C3).
	runID string
	// ScopeTask labels every tool call this agent makes. The task tool sets it on
	// a sub-agent so its writes are attributable to that delegation; empty for a
	// session's own agent (roadmap C3).
	ScopeTask string
	// Session persistence
	SessionStore interface {
		Append(msg types.Message) error
		Flush() error
	}
	History []types.Message // multi-turn conversation history

	// Compression settings
	CompressionThreshold int // token threshold to trigger compression (0 = disabled)
	ContextLength        int // model context window size (0 = unknown)

	// Discovered context length (lowered after context_length_exceeded errors)
	discoveredCtxLen int

	// TodoStorer (used by compression for active-todo injection)
	TodoStorer interface{ FormatForInjection() string }

	SystemPrompt    string
	MaxSteps        int
	MaxTokens       int                    // 0 means unset: the route default, then 4096 applies
	Verbose         bool                   // when true, print detailed tool results
	ShowThinking    bool                   // when true, display reasoning_content from thinking mode
	StreamCallbacks *types.StreamCallbacks // optional streaming callbacks (TUI mode)

	// UsageTotal is every token this Agent has spent, as the provider reported
	// it. A call whose endpoint reports nothing adds an estimate of the text it
	// produced, so the total is a safe over-approximation rather than a lower
	// bound — a provider that omits usage must not silently disable a budget.
	UsageTotal types.Usage

	// Budgets bound that total, in tokens, and stop a run before it makes another
	// provider call. Zero means unlimited. BudgetTokensPerRun covers the run in
	// flight; BudgetTokensPerSession covers every run this Agent has served.
	BudgetTokensPerRun     int
	BudgetTokensPerSession int
	// MaxConsecutiveEmpty is how many consecutive empty responses end the run.
	// Zero means the built-in default (2): one retry is allowed.
	MaxConsecutiveEmpty int

	// runUsage is UsageTotal restricted to the run in flight, reset by each Run.
	runUsage types.Usage

	// runFailures counts, per exact tool call, how many times it has failed in the
	// run in flight. See callRefused: a fresh prompt is a fresh start.
	runFailures map[string]int
	// runEmptyCalls counts the empty responses this run paid for. It is part
	// of the record's llm.call outcome vocabulary, so a summary call that came
	// back empty counts the same as one in the loop.
	runEmptyCalls int

	// Steering is user input that arrived while the run was in flight
	// (issue #269). The loop drains it at a step boundary and sends it as a
	// user message, so the run responds before its next provider call.
	steerMu sync.Mutex
	steers  []string
	// runLive is true from the start of a run until it returns. A Steer with no
	// run to receive it is refused rather than queued for a later one.
	runLive bool

	// runSerial counts the runs this Agent has started, from 1. It is the run's
	// identity for anything that has to tell two runs apart: both begin at step
	// 1, so step and call alone do not name a tool call. The checkpoint store
	// groups one call's pre-images by (run, step, call).
	runSerial int

	// PriceTable prices a call whose route reported no charge. Nil prices
	// nothing, which is reported as an unknown cost rather than as zero.
	PriceTable *PriceTable
	// Now is the clock a declared price is resolved against. It is read once per
	// provider call, at the moment the call starts, because a route bills by the
	// hour the request was made and a long stream can cross the boundary. Nil
	// means time.Now: a test sets it to price a call at a fixed instant.
	Now func() time.Time

	// Trajectory records this agent's runs. Nil records nothing, which is how
	// "off" is spelled for every optional collaborator in this package.
	Trajectory *Trajectory
	// TrajectoryMaxRuns and TrajectoryMaxBytes bound the trajectory store, which
	// is pruned when a run closes. Zero means the package defaults.
	TrajectoryMaxRuns  int
	TrajectoryMaxBytes int64
	// TrajectoryParent, when set, makes every run of this agent a child of that
	// run: a delegated agent writes its own file, named and linked by the parent
	// that started it. The parent hands out the number, so two children of one
	// parent cannot collide.
	TrajectoryParent *TrajectoryRun

	// SessionID names the conversation a run belongs to, when one exists. It is
	// written on every trajectory line, so a run can be traced back to its
	// session; empty is legal, because the TUI mints an id after the first save
	// and a run can start before that.
	SessionID string

	// CostTotal is every cost this Agent knows, per unit, and CostUnknownCalls
	// counts the calls whose cost it does not know. They are kept together
	// because a total without its unknown count overstates what is known:
	// "0.40 USD" and "0.40 USD and three calls nobody priced" are different
	// statements.
	CostTotal        types.CostTotals
	CostUnknownCalls int

	ContentStreamed bool // true when content was streamed via SSE; skip glamour re-print

	// trajRun is the file of the run in flight, nil when nothing is recorded.
	// Every recording site checks it, so an agent with no trajectory costs no
	// clock reads and no allocations beyond this pointer.
	trajRun *TrajectoryRun
	// ttft and ttftSet carry the delay to the first streamed delta of the call in
	// flight: the loop's callback wrapper sets them, recordCall consumes them.
	ttft    time.Duration
	ttftSet bool
	// callStart is when the call in flight was sent, which is what its first
	// delta is measured from. It is the same instant the call is priced at.
	callStart time.Time
}

// callSpend is the token accounting for one provider call: what the provider
// reported, or — for an endpoint that reports nothing — an estimate of the text
// it produced. The second result says which of the two it is.
//
// The fallback covers the output only, so it undercounts the prompt, which is
// why a reported record always wins; its purpose is to keep the boundary moving
// on every call rather than only on the calls whose accounting we like.
func callSpend(resp *types.ChatResponse) (spend types.Usage, reported bool) {
	if resp.Usage != nil {
		return *resp.Usage, true
	}
	n := EstimateTokens(resp.Content) + EstimateTokens(resp.ReasoningContent)
	if n == 0 {
		return types.Usage{}, false
	}
	return types.Usage{CompletionTokens: n, TotalTokens: n}, false
}

// now reads the agent's clock, defaulting to the wall clock. One read per
// provider call, taken before the request is sent, so the call is priced by the
// hour it was made in.
func (a *Agent) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// recordCall accounts one provider call: its tokens and its cost.
//
// Tokens: accumulated into the run and session totals, with a *reported* record
// published to the callbacks. The callback never fires for the estimate
// fallback, so no consumer is handed an estimate dressed as a provider number.
//
// Cost: a charge the route reported wins outright; otherwise a rate the user
// declared for this route and model is applied to the *reported* usage, as of
// startedAt — the instant the request was sent, which is what a time-of-day price
// is keyed on. A call whose tokens we estimated is not priced at all —
// multiplying a declared rate by a guessed token count would dress a second
// estimate as a measurement — and neither is a call with no declared rate. Both
// are counted as unknown, which is not the same as free.
func (a *Agent) recordCall(cb *types.StreamCallbacks, resp *types.ChatResponse, startedAt time.Time, step int) {
	spend, reported := callSpend(resp)
	if reported || spend.TotalTokens > 0 {
		a.UsageTotal = a.UsageTotal.Add(spend)
		a.runUsage = a.runUsage.Add(spend)
		if reported && cb != nil && cb.OnUsage != nil {
			cb.OnUsage(spend)
		}
	}

	event := types.CostEvent{Source: types.CostUnknown}
	switch {
	case resp.Cost != nil:
		event = types.CostEvent{Cost: *resp.Cost, Source: types.CostReported}
	case reported && a.PriceTable != nil:
		// The route that answered prices the call, which is not always the one
		// planned: a failover moves a call to another route, and that route's
		// rate is the bill (roadmap A5, S2). A provider that cannot name itself
		// leaves the fields empty, and the planned route is used.
		key, ok := resp.Route, resp.Route != "" && resp.Model != ""
		if ok {
			key += "/" + resp.Model
		} else {
			key, ok = a.priceKey()
		}
		if ok {
			if cost, priced := a.PriceTable.AmountAt(key, spend, startedAt); priced {
				event = types.CostEvent{Cost: cost, Source: types.CostDeclared}
			}
		}
	}

	if event.Source == types.CostUnknown {
		a.CostUnknownCalls++
	} else {
		a.CostTotal = a.CostTotal.Add(event.Cost)
	}
	if cb != nil && cb.OnCost != nil {
		cb.OnCost(event)
	}

	// The trajectory records the call's duration from the same instant the price
	// was keyed on. This is the one place the clock is read twice for a call,
	// and only when a trajectory is being written: the first read is still the
	// price's, so a route that bills by the hour is unaffected by measuring it.
	if a.trajRun != nil {
		ttft := a.ttft
		a.ttft, a.ttftSet = 0, false
		callOutcome := trajectoryOutcomeFinal
		switch {
		case len(resp.ToolCalls) > 0:
			callOutcome = trajectoryOutcomeToolCalls
		case resp.Content == "":
			callOutcome = trajectoryOutcomeEmpty
		}
		if callOutcome == trajectoryOutcomeEmpty {
			a.runEmptyCalls++
		}
		a.trajRun.LLMCall(step, a.now().Sub(startedAt), ttft, callOutcome, spend, reported, &event,
			resp.Route, resp.Model, resp.Sent)
	}
}

// budgetReached reports the budget that has been spent, if any, with the numbers
// the stop message names.
//
// The session limit is checked first: once a session is out of budget no run may
// start at all, and a fresh run's own total is nowhere near its limit, so the
// session is the fact worth reporting.
func (a *Agent) budgetReached() (which string, limit, spent int, reached bool) {
	if a.BudgetTokensPerSession > 0 && a.UsageTotal.TotalTokens >= a.BudgetTokensPerSession {
		return "session", a.BudgetTokensPerSession, a.UsageTotal.TotalTokens, true
	}
	if a.BudgetTokensPerRun > 0 && a.runUsage.TotalTokens >= a.BudgetTokensPerRun {
		return "run", a.BudgetTokensPerRun, a.runUsage.TotalTokens, true
	}
	return "", 0, 0, false
}

// budgetMessage is what a run returns when it stops at a budget. It is an
// outcome to read, like the step-limit summary, rather than an error: the user
// asked for a bound and got it, and the message says which knob to turn.
func budgetMessage(which string, limit, spent int) string {
	return fmt.Sprintf("Stopped at the %s token budget: %d of %d tokens spent. "+
		"Raise budget.max_tokens_per_%s to continue.", which, spent, limit, which)
}

// ANSI color codes for terminal output.
const (
	colorCyan   = "\033[36m"
	colorGray   = "\033[90m"
	colorYellow = "\033[33m"
	colorDim    = "\033[2m"
	colorReset  = "\033[0m"

	thinkingPrefix = "| "
)

// agentPrefix returns the display prefix based on current mode config.
func (a *Agent) agentPrefix() string {
	if a.Config != nil {
		return "[" + a.Config.Name + "]"
	}
	return "[tinycode]"
}

// stepName prints the step header (always visible) in cyan.
// In TUI mode (StreamCallbacks set), this is handled by the TUI renderer.
func (a *Agent) stepName(format string, args ...any) {
	if a.StreamCallbacks != nil {
		return // TUI mode — direct stdout bypasses Bubble Tea
	}
	fmt.Print("\n" + colorCyan + a.agentPrefix() + " " + fmt.Sprintf(format, args...) + colorReset + "\n")
}

// stepDetail prints detailed output in gray, only when Verbose is enabled.
func (a *Agent) stepDetail(format string, args ...any) {
	if a.StreamCallbacks != nil {
		return
	}
	if a.Verbose {
		fmt.Print(colorGray + a.agentPrefix() + " " + fmt.Sprintf(format, args...) + colorReset + "\n")
	}
}

const (
	MemoryModeNone     = 0
	MemoryModeAuto     = 1
	MemoryModeOnDemand = 2
)

// New creates an Agent with sensible defaults.
func New(provider LLMProvider) *Agent {
	return &Agent{
		Provider: provider,
		SystemPrompt: "You are TinyCode, an AI coding assistant. " +
			"Use tools when needed to accomplish the user's request. " +
			"Think step by step. You have a limited budget of 20 tool calls " +
			"per request — plan which files to read strategically. " +
			"Use bash (tree/find) to explore project structure first, " +
			"then read only the key files needed to answer.",
		MaxSteps: 20,
	}
}

// AddTool registers a tool.
func (a *Agent) AddTool(t Tool) {
	a.Tools = append(a.Tools, t)
}

// getModel returns the agent's model override, or empty string to use provider default.
func (a *Agent) getModel() string {
	if a.Config != nil {
		return a.Config.Model
	}
	return ""
}

// requestedMaxTokens is the completion cap the agent tells the provider about.
// Zero is "unset": the provider picks its route default, then 4096. The config
// override wins over the runtime field, the way MaxSteps does.
func (a *Agent) requestedMaxTokens() int {
	if a.Config != nil && a.Config.MaxTokens > 0 {
		return a.Config.MaxTokens
	}
	return a.MaxTokens
}

// getRoute returns the configured route this agent's calls go to, or empty when
// the agent follows the session's active provider.
func (a *Agent) getRoute() string {
	if a.Config != nil {
		return a.Config.Route
	}
	return ""
}

// samplingPlan is the configured sampling plan a run records at run.start. It
// is always a non-nil object: a run configured with no explicit sampling
// records that as an empty plan, distinct from an old record with no field.
func (a *Agent) samplingPlan() *types.Sampling {
	plan := &types.Sampling{}
	if a.Config != nil {
		plan.Temperature = a.Config.Temperature
		plan.Seed = a.Config.Seed
	}
	return plan
}

// providerFor returns the provider that serves one route. An empty route is the
// agent's own Provider, which is the session's active one.
//
// A route without a resolver is an error rather than a fallback: silently using
// another provider is precisely the bug this exists to fix (roadmap A5).
func (a *Agent) providerFor(route string) (LLMProvider, error) {
	if route == "" {
		if a.Provider == nil {
			return nil, fmt.Errorf("agent %s has no provider", a.agentPrefix())
		}
		return a.Provider, nil
	}
	if a.Resolver == nil {
		return nil, fmt.Errorf("agent %s routes to %q but has no provider resolver", a.agentPrefix(), route)
	}
	return a.Resolver.Resolve(route)
}

// chatProvider resolves the provider for this agent's configuration.
func (a *Agent) chatProvider() (LLMProvider, error) {
	return a.providerFor(a.getRoute())
}

// Steer queues text for the run in flight. It reports false when there is no
// run to receive it — before a run starts, after it returns, or for blank text —
// so a caller can keep the text instead of dropping it.
//
// The loop drains the queue at its next step boundary, after the tool results
// of the step that just ended and before the provider call that follows them
// (issue #269). A message that arrives after the last drain never reaches this
// run's model; it is kept in History for the next one.
func (a *Agent) Steer(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	a.steerMu.Lock()
	defer a.steerMu.Unlock()
	if !a.runLive {
		return false
	}
	a.steers = append(a.steers, text)
	return true
}

// beginSteering opens the queue for one run. It is empty at this point: a
// finished run flushes whatever it could not deliver.
func (a *Agent) beginSteering() {
	a.steerMu.Lock()
	a.runLive = true
	a.steers = nil
	a.steerMu.Unlock()
}

// drainSteers takes everything queued, in arrival order.
func (a *Agent) drainSteers() []string {
	a.steerMu.Lock()
	defer a.steerMu.Unlock()
	if len(a.steers) == 0 {
		return nil
	}
	out := a.steers
	a.steers = nil
	return out
}

// pendingSteers reports whether anything is queued without taking it. The
// final-answer branch uses it to decide whether to continue; the drain itself
// stays at the top of the loop, after compaction, so the text reaches the next
// request verbatim (issue #424).
func (a *Agent) pendingSteers() int {
	a.steerMu.Lock()
	defer a.steerMu.Unlock()
	return len(a.steers)
}

// finishSteering closes the queue and records whatever no drain consumed.
//
// A drained steer is written with the turn (recordTurn). One that arrived after
// the last provider call has to be kept anyway: it is already a user turn in the
// transcript, and losing it would make the next run read a conversation the user
// never had. Drained steers of a run that ended without a recorded turn — an
// error or a cancellation — are kept the same way.
//
// It returns how many messages arrived after the last drain, which is what
// RunResult.Undelivered reports (issue #422).
func (a *Agent) finishSteering(drained []string, recorded bool) int {
	a.steerMu.Lock()
	a.runLive = false
	late := a.steers
	a.steers = nil
	a.steerMu.Unlock()

	var kept []string
	if !recorded {
		kept = append(kept, drained...)
	}
	kept = append(kept, late...)
	if len(kept) == 0 {
		return len(late)
	}
	for _, text := range kept {
		a.History = append(a.History, types.Message{Role: types.RoleUser, Content: text})
		if a.SessionStore != nil {
			a.SessionStore.Append(types.Message{Role: types.RoleUser, Content: text})
		}
	}
	if a.SessionStore != nil {
		if err := a.SessionStore.Flush(); err != nil {
			log.Printf("warning: flush session: %v", err)
		}
	}
	return len(late)
}

// recordTurn adds one finished run's dialogue to the model's multi-turn history
// and to the session log.
//
// It exists because three endings — the step limit, a budget and a terminal
// refusal — used to return without recording anything, so the next run (a
// human's "continue", or a goal round) could not read what this one did
// (issue #258). The normal final answer goes through the same path so the two
// cannot drift.
//
// turn is the ordered conversation the run actually had: the prompt, each
// steering message, and every answer (issue #424). A steered run can answer in a
// new step, so a flattened prompt/steers/answer triple would drop the answer the
// steer replied to.
//
// History keeps the reasoning the model produced; the session log does not, as
// it never did. A dialogue that does not end in assistant text is not recorded:
// there is nothing a later run could read.
func (a *Agent) recordTurn(turn []types.Message) bool {
	if len(turn) == 0 {
		return false
	}
	if last := turn[len(turn)-1]; last.Role != types.RoleAssistant || last.Content == "" {
		return false
	}
	a.History = append(a.History, turn...)
	if a.SessionStore == nil {
		return true
	}
	for _, msg := range turn {
		if msg.Role == types.RoleAssistant {
			// The session log never carried the reasoning block.
			msg.ReasoningContent = ""
		}
		a.SessionStore.Append(msg)
	}
	if err := a.SessionStore.Flush(); err != nil {
		log.Printf("warning: flush session: %v", err)
	}
	return true
}

// runIDSeq numbers runs within this process, so a registry of delegated work can
// tell two agents' run 1 apart.
var runIDSeq atomic.Int64

// RunResult is how a run ended: the answer, the stop reason and the number of
// steps it took. Run and RunWithImages return the answer alone, because that is
// what every existing caller wanted; a caller that has to report the run — a
// service writing run.end — calls RunWithOutcome instead (issue #407).
//
// Stop is one of types.RunStop*; Steps is the same count the trajectory
// records, which means a run stopped by its budget reports the steps that had
// already spent rather than zero.
type RunResult struct {
	Answer string
	Stop   string
	Steps  int
	// Undelivered is how many steering messages arrived after the run's last
	// step boundary: the model never saw them, and History keeps them for the
	// next run. The count exists so an interface can say that instead of
	// letting "queued" stand (issue #422).
	Undelivered int
	// Reason names why a non-final stop ended the run, when the record has
	// that cause. Nil means the run was recorded without one (a "final" stop,
	// or an older record that predates the field).
	Reason *string
}

// Why a non-final stop ended a run. A stop that is its own cause carries its
// own name (budget, blocked, step_limit); these name the causes an error stop
// can hide. Cancellation gets its own reason as well.
const (
	stopReasonResolve          = "resolve_error"
	stopReasonProvider         = "provider_error"
	stopReasonStepLimitSummary = "step_limit_summary_failed"
	stopReasonOther            = "other_error"
	stopReasonCancelled        = "ctx_cancelled"
)

// defaultMaxConsecutiveEmpty is the out-of-the-box bound on consecutive empty
// responses: one retry is allowed, then the run stops with empty_response.
const defaultMaxConsecutiveEmpty = 2

// emptyResponseDirective replaces the old assistant placeholder. A user-role
// note changes the request the model sees without pretending the model said it.
const emptyResponseDirective = "Your last response spent the whole completion budget on reasoning " +
	"and returned nothing. Call a tool or give the final answer now."

// stopReasonError tags an error with the class a record reports. The message
// stays exactly the wrapped error's, so callers and logs see no change.
type stopReasonError struct {
	reason string
	err    error
}

func (e *stopReasonError) Error() string { return e.err.Error() }
func (e *stopReasonError) Unwrap() error { return e.err }

func withStopReason(reason string, err error) error {
	if err == nil {
		return nil
	}
	return &stopReasonError{reason: reason, err: err}
}

// stopReason names the class the deferred recorder writes. An error nobody
// tagged gets the catch-all rather than a guess.
func stopReason(err error) string {
	var tagged *stopReasonError
	if errors.As(err, &tagged) {
		return tagged.reason
	}
	return stopReasonOther
}

// runEndErrorBytes bounds the error text written to a full-capture record.
const runEndErrorBytes = 512

// boundedUTF8 cuts s to at most limit bytes without splitting a rune, so a
// record is always valid UTF-8.
func boundedUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	b := s[:limit]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b
}

// Run executes the ReAct loop for a user prompt.
func (a *Agent) Run(ctx context.Context, prompt string) (answer string, runErr error) {
	return a.RunWithImages(ctx, prompt, nil)
}

// RunWithImages executes the ReAct loop for a prompt with pictures attached to
// it. The images are part of the user message, so every place the turn is
// recorded — the history the next run reads, the session file — keeps them.
func (a *Agent) RunWithImages(ctx context.Context, prompt string, images []types.Image) (answer string, runErr error) {
	result, err := a.RunWithOutcome(ctx, prompt, images)
	return result.Answer, err
}

// RunWithOutcome is RunWithImages with the run's ending as well as its answer:
// the stop reason a client sees and the number of steps. Every exit path sets
// both, including a cancellation and a provider error caused by it.
func (a *Agent) RunWithOutcome(ctx context.Context, prompt string, images []types.Image) (result RunResult, runErr error) {
	// A run that ends — whatever the outcome — is a fact a user hook may want
	// (roadmap C4). The report is deferred so every exit path has one, and it
	// gets its own context: the run's may be cancelled by the time it fires.
	if a.Hooks != nil && !a.Hooks.Empty() {
		defer func() { a.stopHook(result.Answer, runErr) }()
	}
	a.runSerial++
	a.runID = fmt.Sprintf("%s-%d", "run", runIDSeq.Add(1))
	// The steering queue belongs to this run. It is opened before the first
	// provider call so text typed while the run is still building its context
	// reaches the first request (issue #269).
	a.beginSteering()
	a.runEmptyCalls = 0

	// A run is recorded from its first instant, so the file's duration covers
	// everything it did — compression included — rather than only the model
	// calls. The cost totals are captured the same way: CostTotal is replaced on
	// every call rather than mutated, so holding the value from here gives the
	// run's share by subtraction at the end.
	runStarted := time.Time{}
	var costStart types.CostTotals
	unknownStart := 0
	outcome := runOutcome{stop: trajectoryStopFinal}
	if a.recording() {
		runStarted = a.now()
		costStart = a.CostTotal
		unknownStart = a.CostUnknownCalls
		// The run record says which goal this run served and whether a human or
		// the driver started it, so an evaluation can filter driver rounds.
		var goal *types.GoalRunInfo
		if info, ok := types.GoalRoundFrom(ctx); ok {
			goal = &info
		}
		a.trajRun = a.beginTrajectory(prompt, goal)
	}
	defer func() {
		stop := outcome.stop
		var reason *string
		switch {
		case ctx.Err() != nil:
			// A cancelled provider call also returns an error; the cancel is the
			// fact worth recording, because it says who stopped the run.
			stop = trajectoryStopCancelled
			r := stopReasonCancelled
			reason = &r
		case runErr != nil:
			stop = trajectoryStopError
			r := stopReason(runErr)
			reason = &r
		}
		if stop != trajectoryStopFinal && reason == nil {
			r := stop
			reason = &r
		}
		var details RunEndDetails
		details.Reason = reason
		emptyCalls := a.runEmptyCalls
		details.EmptyCalls = &emptyCalls
		if runErr != nil && a.trajRun != nil && a.trajRun.trajectory != nil &&
			a.trajRun.trajectory.capture == TrajectoryCaptureFull {
			text := boundedUTF8(runErr.Error(), runEndErrorBytes)
			details.Error = &text
		}
		result.Stop = stop
		result.Steps = outcome.steps
		result.Reason = reason
		a.finishTrajectory(stop, outcome.steps, runStarted, costStart, unknownStart, details)
		result.Undelivered = a.finishSteering(outcome.steers, outcome.turnRecorded)
	}()
	// A route is resolved before anything is spent. A pin that names no
	// configured provider is a configuration error, and the run says so instead
	// of sending the request to whichever provider happens to be active
	// (roadmap A5).
	provider, err := a.chatProvider()
	if err != nil {
		return RunResult{}, withStopReason(stopReasonResolve, err)
	}
	// Resolve system prompt from config, falling back to Agent.SystemPrompt
	sysPrompt := a.SystemPrompt
	if a.Config != nil && a.Config.SystemPrompt != "" {
		sysPrompt = a.Config.SystemPrompt
	}
	messages := []types.Message{
		{Role: types.RoleSystem, Content: sysPrompt},
	}

	// Load multi-turn history, skipping messages that would cause API errors
	// Compress history if it exceeds the threshold
	compressed, err := a.compressHistory(ctx, a.History)
	if err == nil && compressed != nil {
		a.History = compressed
	}
	for _, msg := range a.History {
		// Skip assistant messages with neither content nor tool_calls
		if msg.Role == types.RoleAssistant && msg.Content == "" && len(msg.ToolCalls) == 0 {
			continue
		}
		messages = append(messages, msg)
	}

	// Inject long-term memory if enabled. The query is the prompt, capped: a
	// pasted file is not a search query. A failure to reach the store is logged
	// and skipped — a run must not fail because a memory did not load.
	if a.Memory != nil && a.MemoryMode == MemoryModeAuto {
		limit := a.MemoryRecallLimit
		if limit <= 0 {
			limit = DefaultMemoryRecallLimit
		}
		memories, err := a.Memory.Recall(ctx, memoryQuery(prompt), limit)
		switch {
		case err != nil:
			tlog.Warn("agent.memory", "recall failed", "error", err)
		case len(memories) > 0:
			messages = append(messages, types.Message{
				Role:    types.RoleSystem,
				Content: memoryMessage(memories),
			})
			tlog.Debug("agent.memory", "recalled", "count", len(memories), "mode", a.agentPrefix())
		}
	}

	messages = append(messages, types.Message{Role: types.RoleUser, Content: prompt, Images: images})
	// The turn History will record starts at the prompt: system context,
	// remembered facts and tool traffic are not part of a later run's dialogue
	// (issue #424).
	outcome.turn = []types.Message{{Role: types.RoleUser, Content: prompt, Images: images}}

	samplingPlan := a.samplingPlan()
	maxConsecutiveEmpty := a.MaxConsecutiveEmpty
	if maxConsecutiveEmpty <= 0 {
		maxConsecutiveEmpty = defaultMaxConsecutiveEmpty
	}
	consecutiveEmpty := 0
	step := 0
	// Resolve max steps from config, falling back to Agent.MaxSteps
	maxSteps := a.MaxSteps
	if a.Config != nil && a.Config.MaxSteps > 0 {
		maxSteps = a.Config.MaxSteps
	}

	// Freeze this run's file-effect policy onto its context, not into package
	// state, so concurrent runs — including sub-agents — cannot change a mode
	// or a writable root for each other. A policy already on the context wins:
	// a caller that set a boundary meant it, and a nested run must not widen it
	// by starting with one of its own.
	if _, ok := types.SandboxPolicyFrom(ctx); !ok {
		mode := types.SandboxWorkspaceWrite
		if a.Config != nil && a.Config.Name == "plan" {
			mode = types.SandboxReadOnly
		}
		projectRoot, roots := types.ResolveSandboxRoots(mode)
		ctx = types.WithSandboxPolicy(ctx, types.SandboxPolicy{
			Mode:        mode,
			ProjectRoot: projectRoot,
			Roots:       roots,
			Source:      "agent " + a.agentPrefix(),
		})
	}

	// The run's own spend is measured from here, whatever the session has already
	// spent. A nested run (a sub-agent) has its own Agent and so its own totals.
	a.runUsage = types.Usage{}
	// So is the record of which calls have already failed this run.
	a.runFailures = nil

	for step < maxSteps {
		tlog.Info("agent.loop", "llm call", "step", step, "mode", a.agentPrefix())

		// A budget is enforced here, before the call that would spend, because
		// this is the only place in the loop that spends. Checking after the call
		// would let every run overshoot by one call; the call that crossed the
		// line is already counted, and the message reports the real numbers.
		if which, limit, spent, reached := a.budgetReached(); reached {
			msg := budgetMessage(which, limit, spent)
			outcome.stop = trajectoryStopBudget
			tlog.Info("agent.loop", "budget reached", "budget", which, "limit", limit, "spent", spent, "steps", step)
			outcome.turn = append(outcome.turn, types.Message{Role: types.RoleAssistant, Content: msg})
			outcome.turnRecorded = a.recordTurn(outcome.turn)
			return RunResult{Answer: msg}, nil
		}

		// The outcome counts the step that is about to make a model call, not
		// the ones completed: a run that stops inside step 2 has still done two
		// steps, while a run stopped by the budget check above has done none.
		outcome.steps = step + 1

		// Build tool definitions, filtering by config permissions
		toolDefs := make([]types.ToolDef, 0, len(a.Tools))
		for _, t := range a.Tools {
			if a.Config != nil && !ToolAllowedFor(a.Config, t.Name) {
				continue // skip tools not allowed in current mode
			}
			toolDefs = append(toolDefs, types.ToolDef{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			})
		}
		// Determine streaming callbacks: use Agent-level if set (TUI mode),
		// otherwise create default callbacks for terminal display.
		callbacks := a.StreamCallbacks
		tlog.Debug("agent.loop", "callbacks_check", "step", step, "has_callbacks", callbacks != nil)
		if callbacks == nil {
			var reasoningFirstToken bool
			callbacks = &types.StreamCallbacks{
				OnReasoningDelta: func(text string) {
					if a.ShowThinking {
						if !reasoningFirstToken {
							reasoningFirstToken = true
							fmt.Print(colorDim + colorYellow + thinkingPrefix)
						}
						fmt.Print(text)
					}
				},
				OnTextDelta: func(text string) {
					fmt.Print(colorReset + text)
				},
				OnRetry: func(attempt, maxAttempts int, err error) {
					// A backoff is a pause, and a pause with no line printed
					// looks like a hang.
					fmt.Printf("\n%sretrying (%d/%d): %v%s\n", colorYellow, attempt, maxAttempts, err, colorReset)
				},
				OnFailover: func(from, to string, err error) {
					// A route change is a decision the user is paying for, so
					// it is announced rather than silently taken.
					fmt.Printf("\n%srouting %s → %s: %v%s\n",
						colorYellow, from, to, err, colorReset)
				},
			}
		}

		// Compaction of the run's own traffic happens here, at a step boundary and
		// before the call that would spend the context: the cut snaps to a round
		// boundary, so a tool_calls message never loses its results (roadmap B5).
		if compacted, changed := a.compactRunMessages(ctx, messages, step); changed {
			messages = compacted
		}

		// Steering arrives between steps (issue #269). Draining here puts the
		// message after the tool results of the step that just ended and before
		// the call that would spend, so it reaches the provider in the request
		// that follows the one it interrupted. It is recorded with the turn
		// when the run ends.
		for _, text := range a.drainSteers() {
			messages = append(messages, types.Message{Role: types.RoleUser, Content: text})
			outcome.steers = append(outcome.steers, text)
			outcome.turn = append(outcome.turn, types.Message{Role: types.RoleUser, Content: text})
			tlog.Info("agent.loop", "steering", "step", step, "chars", len(text))
		}

		// The step is timed and the first delta captured only when something is
		// recording: a reader of the #225 invariant is entitled to the clock
		// being read once per call when no trajectory is being written.
		stepStarted := time.Time{}
		if a.trajRun != nil {
			stepStarted = a.now()
			callbacks = a.recordFirstDelta(callbacks)
		}
		// The failover record needs the step, which the provider cannot know:
		// the wrapper reports route changes through the callbacks, and this is
		// where the loop attaches them to the run's file (roadmap A5, S3).
		callbacks = a.recordFailover(callbacks, step)

		// Call provider
		started := a.now()
		a.callStart = started
		resp, err := provider.Chat(ctx, types.ChatRequest{
			Messages:        messages,
			Tools:           toolDefs,
			MaxTokens:       a.requestedMaxTokens(),
			Model:           a.getModel(),
			Temperature:     samplingPlan.Temperature,
			Seed:            samplingPlan.Seed,
			EmptyRetries:    consecutiveEmpty,
			StreamCallbacks: callbacks,
		})
		if err != nil {
			tlog.Error("agent.loop", "llm error", "step", step, "error", err)
			a.HandleContextError(err)
			return RunResult{}, withStopReason(stopReasonProvider, fmt.Errorf("LLM call failed: %w", err))
		}
		a.recordCall(callbacks, resp, started, step)

		// Reasoning already handled by streaming callback (OnReasoningDelta)
		if a.ShowThinking {
			fmt.Print(colorReset)
		}

		// No tool calls → final answer
		if len(resp.ToolCalls) == 0 {
			// Degenerate case: empty content with no tool calls
			// LLM spent all tokens on reasoning and produced nothing.
			if resp.Content == "" {
				consecutiveEmpty++
				tlog.Warn("agent.loop", "empty_response", "step", step, "mode", a.agentPrefix(),
					"reasoning_len", len(resp.ReasoningContent), "consecutive", consecutiveEmpty,
					"max", maxConsecutiveEmpty)
				if consecutiveEmpty >= maxConsecutiveEmpty {
					// The bound stops the spend with a class of its own rather than
					// letting the step budget decide where the clock ran out.
					outcome.stop = trajectoryStopEmpty
					return RunResult{}, nil
				}
				// The request must change, never be re-sent unchanged: a directive
				// names the failure and asks for an action.
				messages = append(messages, types.Message{
					Role:    types.RoleUser,
					Content: emptyResponseDirective,
				})
				step++
				continue
			}
			consecutiveEmpty = 0

			tlog.Info("agent.loop", "answer", "step", step, "mode", a.agentPrefix(), "resp_len", len(resp.Content))
			a.ContentStreamed = true
			// An answer is a step, not necessarily the end. A steering message
			// that arrived while this call produced the answer is the user's
			// reply to it, so the run continues and answers it in a new step
			// instead of closing and handing the text to the next run
			// (issue #424).
			answer := types.Message{
				Role:             types.RoleAssistant,
				Content:          resp.Content,
				ReasoningContent: resp.ReasoningContent,
			}
			outcome.turn = append(outcome.turn, answer)
			if a.trajRun != nil {
				a.trajRun.StepEnd(step, a.now().Sub(stepStarted))
			}
			if a.pendingSteers() > 0 {
				// The answer joins the conversation the next call sees; the
				// steer itself is drained at the top of the loop, after
				// compaction, so its text reaches the request verbatim.
				answer.ReasoningSignature = resp.ReasoningSignature
				messages = append(messages, answer)
				tlog.Info("agent.loop", "continuing after steering", "step", step)
				if callbacks != nil && callbacks.OnStepDone != nil {
					callbacks.OnStepDone()
				}
				if callbacks != nil && callbacks.OnRunEvent != nil {
					callbacks.OnRunEvent(types.RunEvent{Type: types.RunEventStepDone, Step: step})
				}
				step++
				continue
			}
			outcome.turnRecorded = a.recordTurn(outcome.turn)
			return RunResult{Answer: resp.Content}, nil
		}
		consecutiveEmpty = 0

		// Multiple tool calls in one step
		toolCalls := resp.ToolCalls
		tlog.Debug("agent.loop", "tool calls", "step", step, "count", len(toolCalls))

		// Build tool names string for step header
		names := make([]string, len(toolCalls))
		for i, tc := range toolCalls {
			names[i] = tc.Name
		}
		a.stepName("[step %d] calling tools: %s", step, strings.Join(names, ", "))

		// Append assistant message with ALL tool calls
		assistantMsg := types.Message{
			Role:             types.RoleAssistant,
			Content:          "",
			ReasoningContent: resp.ReasoningContent,
			// The signature travels with the thinking text: a vendor that signs
			// its reasoning rejects the next step when the block comes back
			// unsigned (roadmap A6).
			ReasoningSignature: resp.ReasoningSignature,
		}
		assistantMsg.ToolCalls = make([]types.ToolCall, len(toolCalls))
		for i, tc := range toolCalls {
			assistantMsg.ToolCalls[i] = types.ToolCall{
				ID:        tc.ID,
				Name:      tc.Name,
				Arguments: tc.Arguments,
			}
		}
		messages = append(messages, assistantMsg)

		// Execute each tool call and collect results
		for idx, tc := range toolCalls {
			tlog.Debug("agent.loop", "tool_check", "step", step, "tool", tc.Name, "has_callbacks", callbacks != nil, "has_ontoolcall", callbacks != nil && callbacks.OnToolCall != nil)
			if callbacks != nil && callbacks.OnToolCall != nil {
				// Extract a short argument summary for display
				argSummary := ""
				if tc.Arguments != "" {
					var raw map[string]any
					if err := json.Unmarshal([]byte(tc.Arguments), &raw); err == nil {
						for _, v := range raw {
							if s, ok := v.(string); ok {
								argSummary = s
								break
							}
						}
					}
					if argSummary == "" && len(tc.Arguments) > 60 {
						argSummary = tc.Arguments[:60] + "..."
					}
				}
				callbacks.OnToolCall(tc.Name, argSummary)
			}
			if callbacks != nil && callbacks.OnRunEvent != nil {
				callbacks.OnRunEvent(types.RunEvent{
					Type:   types.RunEventToolCall,
					Step:   step,
					Index:  idx,
					CallID: tc.ID,
					Name:   tc.Name,
				})
			}
		}
		tlog.Info("agent.loop", "tool calls", "step", step, "count", len(toolCalls))

		// Execute all tool calls concurrently
		type toolResult struct {
			Index     int
			Name      string
			Args      string
			Result    string
			Truncated string
			IsBlock   bool
			Duration  time.Duration
		}
		ch := make(chan toolResult, len(toolCalls))
		for idx, tc := range toolCalls {
			idx, tc := idx, tc
			go func() {
				a.stepDetail("[step %d] calling %s: %s", step, tc.Name, tc.Arguments)
				tlog.Info("agent.loop", "tool exec", "step", step, "tool", tc.Name)
				toolStarted := time.Time{}
				if a.trajRun != nil {
					toolStarted = a.now()
				}

				var result string
				// The scope of the call that actually runs, kept so the result
				// post-processing below can attribute what the harness did to it
				// (issue #387: a truncated read retracts that call's view).
				var callScope types.ToolCallScope
				// A panicking tool must not take down the whole agent: convert
				// it into an error result for this tool call only.
				func() {
					defer func() {
						if r := recover(); r != nil {
							result = fmt.Sprintf("error: tool %s panicked: %v", tc.Name, r)
							tlog.Error("agent.loop", "tool panic", "tool", tc.Name,
								"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
						}
					}()

					found := false
					for _, t := range a.Tools {
						if t.Name == tc.Name {
							if a.Config != nil && !ToolAllowedFor(a.Config, t.Name) {
								result = fmt.Sprintf("[DENIED] %s is not available in %s mode.", t.Name, a.Config.Name)
								found = true
								break
							}
							found = true
							var args map[string]any
							if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
								// Unparseable arguments can loop as surely as a failing
								// call, so they are counted under the raw text.
								key := rawCallKey(t.Name, tc.Arguments)
								if a.callRefused(key) {
									result = repeatMessage(t.Name, a.runFailures[key])
								} else {
									a.noteCallFailure(key)
									result = fmt.Sprintf("error parsing args: %v", err)
								}
								break
							}
							// One identity per call, so a model repeating a failing call
							// is recognised even when the JSON key order differs.
							key := toolCallKey(t.Name, args)
							if a.callRefused(key) {
								result = repeatMessage(t.Name, a.runFailures[key])
							} else if problems := ValidateArgs(t.Parameters, args); len(problems) > 0 {
								// Not executed: the schema the model was shown is the
								// contract, and a call that breaks it is answered with
								// what is wrong rather than with whatever the tool's own
								// parsing happened to say.
								a.noteCallFailure(key)
								result = InvalidArgsMessage(t.Name, problems)
							} else {
								// The call's own scope travels with it: a layer below
								// that records what a tool touched (the checkpoint
								// store) needs to attribute it to this call, and two
								// runs in one process reuse step 1, so the run
								// counter is what keeps them apart.
								//
								// The scope is extended rather than replaced: the
								// caller seeds the session (the TUI mints it on its
								// first save, so the loop cannot know it), and the
								// fields below are the ones only the loop can fill.
								scope, _ := types.ToolCallScopeFrom(ctx)
								scope.Tool, scope.Run, scope.Step, scope.Call = t.Name, a.runSerial, step, idx
								callScope = scope
								// The task label is set, not inherited: a sub-agent's
								// calls must not carry the parent's label, and the
								// default (empty) is the session's own work.
								scope.Task = a.ScopeTask
								scope.RunID = a.runID
								// A user hook may refuse the call before it runs
								// (roadmap C4). The refusal is the tool result, so the
								// model reads it and can choose another way.
								if refusal := a.preToolHook(ctx, t.Name, tc.Arguments, scope, step); refusal != "" {
									a.noteCallFailure(key)
									result = refusal
								} else {
									var execErr error
									result, execErr = t.Execute(types.WithToolCallScope(ctx, scope), args)
									if execErr != nil {
										a.noteCallFailure(key)
										result = fmt.Sprintf("error: %v", execErr)
									}
									a.postToolHook(ctx, t.Name, tc.Arguments, result, execErr, scope, step)
									// A write invalidates what the last test run said, so
									// the suite runs here when the user asked for it
									// (roadmap C5). `bash` is out of the set: its
									// effects are not one file, and running the suite
									// after every command would be unbounded.
									if a.TestAfterWrite && execErr == nil && verify.IsWriteTool(t.Name) {
										result = a.runTestsForResult(ctx, result)
									}
								}
							}
							break
						}
					}
					if !found {
						result = fmt.Sprintf("unknown tool: %s", tc.Name)
					}
				}()

				if callbacks != nil && callbacks.OnToolResult != nil {
					callbacks.OnToolResult(tc.Name)
				}

				// A terminal refusal is one nothing the model tries can change
				// — a capability the machine lacks, or a configured rule. The
				// loop reports it instead of spending another model turn on it.
				isBlock := types.RefusalIsTerminal(result)

				trunc := TruncateOutput(result)
				// What the model did not receive is not a view it can write
				// back from (issue #387).
				noteTruncatedRead(ctx, callScope, tc.Name, tc.Arguments, trunc.OmittedLines)

				// The size is what the model received, not what the tool
				// produced: a consumer that budgets on it is budgeting on what
				// the run actually consumed.
				if callbacks != nil && callbacks.OnRunEvent != nil {
					callbacks.OnRunEvent(types.RunEvent{
						Type:   types.RunEventToolResult,
						Step:   step,
						Index:  idx,
						CallID: tc.ID,
						Name:   tc.Name,
						Status: WireToolStatus(result),
						Bytes:  len(trunc.Content),
					})
				}

				toolDuration := time.Duration(0)
				if a.trajRun != nil {
					toolDuration = a.now().Sub(toolStarted)
				}
				ch <- toolResult{
					Index:     idx,
					Name:      tc.Name,
					Args:      tc.Arguments,
					Result:    result,
					Truncated: trunc.Content,
					IsBlock:   isBlock,
					Duration:  toolDuration,
				}
			}()
		}

		// Collect results in index order
		results := make([]toolResult, len(toolCalls))
		for range toolCalls {
			r := <-ch
			results[r.Index] = r
		}

		// Process results in order
		for _, r := range results {
			tlog.Debug("agent.loop", "tool result", "step", step, "tool", r.Name, "size", len(r.Result))

			if len(r.Result) > 500 {
				a.stepDetail("[step %d] tool result (%s, %d chars):\n%s...", step, r.Name, len(r.Result), r.Result[:500])
			} else {
				a.stepDetail("[step %d] tool result (%s, %d chars):\n%s", step, r.Name, len(r.Result), r.Result)
			}

			if r.IsBlock {
				outcome.stop = trajectoryStopBlocked
				if a.trajRun != nil {
					// The step ends here rather than at the loop's tail, and the
					// calls after this one in the same step were never written:
					// a terminal refusal stops the run, which is the fact the
					// record carries.
					a.trajRun.StepEnd(step, a.now().Sub(stepStarted))
				}
				a.stepName("[step %d] security block detected, bypassing LLM", step)
				outcome.turn = append(outcome.turn, types.Message{Role: types.RoleAssistant, Content: r.Result})
				outcome.turnRecorded = a.recordTurn(outcome.turn)
				return RunResult{Answer: r.Result}, nil
			}

			messages = append(messages, types.Message{
				Role:       types.RoleTool,
				Content:    r.Truncated,
				Name:       r.Name,
				ToolCallID: toolCalls[r.Index].ID,
			})
		}
		// The step is written in call order, not completion order: the calls ran
		// concurrently, and a file whose lines move between runs is not one an
		// evaluator can diff.
		if a.trajRun != nil {
			for _, r := range results {
				a.trajRun.ToolCall(step, r.Index, r.Name, r.Args, r.Result, r.Duration, toolStatus(r.Result))
			}
			a.trajRun.StepEnd(step, a.now().Sub(stepStarted))
		}

		// Step boundary — signal the TUI to prepare a new message for the next step
		if callbacks != nil && callbacks.OnStepDone != nil {
			callbacks.OnStepDone()
		}
		if callbacks != nil && callbacks.OnRunEvent != nil {
			callbacks.OnRunEvent(types.RunEvent{Type: types.RunEventStepDone, Step: step})
		}
		step++
	}

	// Max steps reached: inject forced summary
	outcome.stop = trajectoryStopStepLimit
	tlog.Warn("agent.loop", "max steps", "steps", maxSteps)
	messages = append(messages, types.Message{
		Role:    types.RoleUser,
		Content: fmt.Sprintf("You have reached the maximum step limit (%d steps). No more tool calls are allowed. Please summarize what you have accomplished so far and what remains to be done.", maxSteps),
	})
	// Force one more LLM call with no tools available
	for _, text := range a.drainSteers() {
		messages = append(messages, types.Message{Role: types.RoleUser, Content: text})
		outcome.steers = append(outcome.steers, text)
		outcome.turn = append(outcome.turn, types.Message{Role: types.RoleUser, Content: text})
	}
	summaryCallbacks := &types.StreamCallbacks{
		OnReasoningDelta: func(text string) {},
		OnTextDelta: func(text string) {
			if a.StreamCallbacks != nil && a.StreamCallbacks.OnTextDelta != nil {
				a.StreamCallbacks.OnTextDelta(text)
			} else {
				fmt.Print(text)
			}
		},
		OnUsage: func(usage types.Usage) {
			if a.StreamCallbacks != nil && a.StreamCallbacks.OnUsage != nil {
				a.StreamCallbacks.OnUsage(usage)
			}
		},
		OnCost: func(event types.CostEvent) {
			if a.StreamCallbacks != nil && a.StreamCallbacks.OnCost != nil {
				a.StreamCallbacks.OnCost(event)
			}
		},
		OnRetry: func(attempt, maxAttempts int, err error) {
			if a.StreamCallbacks != nil && a.StreamCallbacks.OnRetry != nil {
				a.StreamCallbacks.OnRetry(attempt, maxAttempts, err)
			}
		},
		OnFailover: func(from, to string, err error) {
			if a.StreamCallbacks != nil && a.StreamCallbacks.OnFailover != nil {
				a.StreamCallbacks.OnFailover(from, to, err)
			}
		},
	}
	// The summary is a call like any other: a failover it makes belongs to the
	// step that asked for it and to the run's record (roadmap A5, S3).
	summaryCallbacks = a.recordFailover(summaryCallbacks, step)
	started := a.now()
	resp, err := provider.Chat(ctx, types.ChatRequest{
		Messages:        messages,
		Tools:           nil, // no tools — LLM must output text only
		MaxTokens:       a.requestedMaxTokens(),
		Model:           a.getModel(),
		Temperature:     samplingPlan.Temperature,
		Seed:            samplingPlan.Seed,
		StreamCallbacks: summaryCallbacks,
	})
	if err != nil {
		return RunResult{}, withStopReason(stopReasonStepLimitSummary, fmt.Errorf("step limit summary failed: %w", err))
	}
	a.recordCall(summaryCallbacks, resp, started, step)
	outcome.turn = append(outcome.turn, types.Message{
		Role:             types.RoleAssistant,
		Content:          resp.Content,
		ReasoningContent: resp.ReasoningContent,
	})
	outcome.turnRecorded = a.recordTurn(outcome.turn)
	return RunResult{Answer: resp.Content}, nil
}

// CompressHistory compresses a.History in-place using the agent's provider for
// summarization. The caller's context bounds the summarization call, so a
// cancel ends a stalled summarizer instead of waiting for the provider's own
// timeout (which the Ollama provider does not have).
//
// It reports whether the history was replaced and returns the summarizer error,
// if any. On error or cancellation a.History is left untouched, so a caller can
// retry with the transcript it already had.
func (a *Agent) CompressHistory(ctx context.Context) (bool, error) {
	before := len(a.History)
	compressed, err := a.compressHistory(ctx, a.History)
	if err != nil {
		return false, err
	}
	if compressed == nil {
		return false, nil
	}
	a.History = compressed
	return len(a.History) < before, nil
}
