package types

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Role constants for messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message represents a single message in the conversation.
type Message struct {
	Role             string     `json:"role"`
	Content          string     `json:"content"`
	Name             string     `json:"name,omitempty"`
	ToolCallID       string     `json:"tool_call_id,omitempty"`
	ToolCalls        []ToolCall `json:"tool_calls,omitempty"`
	ReasoningContent string     `json:"reasoning_content,omitempty"` // DeepSeek thinking mode
	// ReasoningSignature is the vendor's receipt for the reasoning block, when
	// the vendor issues one. Anthropic and Bedrock require a thinking block to be
	// sent back unmodified — signature included — on the next step of a
	// tool-using turn, so the agent carries it from the response onto the
	// assistant message (roadmap A6). Providers that do not sign reasoning leave
	// it empty.
	ReasoningSignature string `json:"reasoning_signature,omitempty"`
	// Pinned keeps this message out of compression. A pin is written to the
	// session file with the message it protects, so a resumed conversation
	// still honours it (roadmap B5).
	Pinned bool `json:"pinned,omitempty"`
	// Steer marks a user message that was typed while the run was streaming
	// and injected at the next step boundary rather than starting a new turn
	// (issue #269). It changes only how the transcript presents the message;
	// the model sees an ordinary user message.
	Steer bool `json:"steer,omitempty"`
	// Images are the pictures attached to a user message (roadmap D1). They
	// travel with the message into the request, into the session file and back
	// on resume; a provider serializes them as its own content block.
	Images []Image `json:"images,omitempty"`
}

// Memory represents a remembered fact.
type Memory struct {
	// ID identifies the fact within its store. It is what Forget takes, and the
	// local store derives it from the content so remembering the same fact twice
	// is idempotent rather than a duplicate (docs/memory-decision.md).
	ID string `json:"id,omitempty"`
	// Key is a human-readable label — what the fact is about, not its identity.
	Key   string `json:"key"`
	Value string `json:"value"`
	// Source records who wrote it: "user" for a fact the person typed, "auto"
	// for a summarised one when that exists. Empty when the backend cannot say.
	Source string `json:"source,omitempty"`
	// CreatedAt is when the fact entered the store.
	CreatedAt time.Time `json:"created_at,omitzero"`
}

// MemoryStore is the abstraction for long-term knowledge.
type MemoryStore interface {
	Remember(key, value string) error
	// Recall carries the run's context: it runs at the top of every run, so an
	// endpoint that stops answering must be abandoned when the run is cancelled.
	// The other three are user-initiated and bounded by the store's own timeout.
	Recall(ctx context.Context, query string, limit int) ([]Memory, error)
	// Forget removes the fact with this id, as returned by List. A backend that
	// cannot delete reports an error: a delete that silently does nothing is
	// indistinguishable from one that worked, which is not a state a user can
	// consent to.
	Forget(id string) error
	List() ([]Memory, error)
}

// ChatRequest holds parameters for an LLM chat call.
type ChatRequest struct {
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int
	Model     string // optional: override provider's default model
	// Temperature and Seed are the sampling settings the caller asks for. A
	// nil pointer leaves the choice to the route; a pointer to zero is an
	// explicit zero, which is a different request.
	Temperature *float64
	Seed        *int
	// EmptyRetries is how many consecutive empty responses preceded this call.
	// Providers that resolve a completion cap use it to raise the cap by a
	// factor of 2 per retry, bounded by the route's ceiling. Zero for a normal
	// call.
	EmptyRetries    int
	StreamCallbacks *StreamCallbacks // optional SSE callbacks for real-time display
}

// StreamCallbacks provides real-time streaming callbacks for SSE responses.
type StreamCallbacks struct {
	OnReasoningDelta func(text string)
	OnTextDelta      func(text string)
	OnToolCall       func(name string, arg string)             // called before each tool execution
	OnToolResult     func(name string)                         // called after each tool result
	OnStepDone       func()                                    // called after all tools complete for one step
	OnUsage          func(usage Usage)                         // called once per LLM call that reported token usage
	OnCost           func(event CostEvent)                     // called once per LLM call, including one whose cost is unknown
	OnRetry          func(attempt, maxAttempts int, err error) // called before a provider request is re-sent after a transient failure
	OnFailover       func(from, to string, err error)          // called before a request is sent to another route, once per failed route
	// OnRunEvent carries the same three boundaries with the identity the
	// string callbacks above cannot: which call it was, where it sat in its
	// step, and how it ended. A front end that renders text keeps using the
	// callbacks above; a consumer that has to correlate a call with its result —
	// a service streaming events, an evaluator reading a run — needs this one.
	// Tool results arrive from the execution goroutines, so a consumer that
	// appends to shared state has to serialize the calls itself.
	OnRunEvent func(event RunEvent)
}

// RunEvent is one observation on a run's event seam: a tool call about to run,
// its result, or the end of a step. The three fields that only apply to one
// kind are zero elsewhere.
//
// A step.done marks the boundary the TUI's OnStepDone signals: the step's tools
// finished and another step follows. The final answer ends the run instead of
// starting one, so it has no boundary of its own.
//
// (Step, Index) is the unique identity of a tool call within a run, which is
// what a consumer correlates a result with. CallID is the provider's own id and
// is not unique on every route: Gemini and Ollama name a call by its function,
// so two calls to the same tool in one step share it.
type RunEvent struct {
	Type   string // RunEventToolCall, RunEventToolResult or RunEventStepDone
	Step   int    // the loop's step number, the one the trajectory records
	Index  int    // tool events: position within the step
	CallID string // tool events: the provider's call id
	Name   string // tool events: the tool name
	Status string // tool.result: RunStatusOK, RunStatusError or RunStatusDenied
	Bytes  int    // tool.result: size of the text the model received
}

// The kinds a RunEvent can carry.
const (
	RunEventToolCall   = "tool.call"
	RunEventToolResult = "tool.result"
	RunEventStepDone   = "step.done"
)

// The outcome vocabulary a tool result travels with. It is coarser than the
// trajectory's on purpose: a record a person reads benefits from refused versus
// blocked, while a client only needs to know whether it may act on the result.
const (
	RunStatusOK     = "ok"
	RunStatusError  = "error"
	RunStatusDenied = "denied"
)

// The vocabulary a run ends with. It is the set the trajectory records and the
// one a service reports as run.end's stop_reason (docs/service-mode.md §5), so a
// run reads the same whether it is taken from its record or from the run's own
// result.
const (
	RunStopFinal     = "final"
	RunStopBudget    = "budget"
	RunStopBlocked   = "blocked"
	RunStopStepLimit = "step_limit"
	RunStopCancelled = "cancelled"
	RunStopError     = "error"
	// RunStopEmpty ends a run after the consecutive empty-response bound was
	// reached; the run did not fail with an error.
	RunStopEmpty = "empty_response"
)

// Usage is the token accounting a provider reported for one request.
//
// It travels as a pointer on ChatResponse because "this endpoint reported no
// usage" and "it reported zero tokens" are different facts: the first has to
// fall back to an estimate, the second must not.
//
// The fields are one per *billing lane*, not one per wire name. A route that
// reports prompt_tokens_details.cached_tokens and one that reports DeepSeek's
// prompt_cache_hit_tokens mean the same thing, and both land in
// CachedPromptTokens, so nothing downstream has to know which route it is on.
// The detail fields are part of the counts beside them, not extra tokens:
// CachedPromptTokens and ReasoningTokens are subsets of PromptTokens and
// CompletionTokens respectively.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`

	// CachedPromptTokens is the part of PromptTokens the provider served from a
	// cache, billed below the standard input rate.
	CachedPromptTokens int `json:"cached_prompt_tokens,omitempty"`
	// CacheWriteTokens is the part written *into* an explicit cache, billed
	// above the standard input rate by the providers that charge for it.
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
	// ReasoningTokens is the part of CompletionTokens spent on reasoning, which
	// some providers price separately from the answer.
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`
}

// Add returns the sum of two usage records, so a caller can accumulate a
// session total without adding the fields itself.
func (u Usage) Add(v Usage) Usage {
	return Usage{
		PromptTokens:       u.PromptTokens + v.PromptTokens,
		CompletionTokens:   u.CompletionTokens + v.CompletionTokens,
		TotalTokens:        u.TotalTokens + v.TotalTokens,
		CachedPromptTokens: u.CachedPromptTokens + v.CachedPromptTokens,
		CacheWriteTokens:   u.CacheWriteTokens + v.CacheWriteTokens,
		ReasoningTokens:    u.ReasoningTokens + v.ReasoningTokens,
	}
}

// Cost is money, with the unit it is denominated in.
//
// The unit is not decoration: a provider may bill in its own credits while a
// user-declared price is in the currency of their invoice, and adding those
// together would produce a number with no meaning. Callers accumulate per
// currency rather than across it.
type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// CostSource says where a cost number came from. It is the same distinction the
// usage path draws between a reported record and an estimate, and it exists so
// that "we do not know what this call cost" can never be displayed as zero.
type CostSource string

const (
	// CostUnknown means no reported cost and no declared price: the call's cost
	// is not known, which is not the same as its being free.
	CostUnknown CostSource = "unknown"
	// CostReported means the provider said what it charged.
	CostReported CostSource = "reported"
	// CostDeclared means it was computed from a price the user declared; it is
	// an estimate of the bill, not a reading of it.
	CostDeclared CostSource = "declared"
)

// CostEvent is what one provider call cost, and where that number came from.
type CostEvent struct {
	Cost   Cost       `json:"cost"`
	Source CostSource `json:"source"`
}

// CostTotals accumulates money per unit.
//
// The unit is part of the key because two routes can bill differently — an
// account's own credits beside the currency of the user's invoice — and summing
// those into one number would produce something no one can act on. An empty
// currency key collects amounts whose route did not name a unit.
type CostTotals map[string]float64

// Add returns the totals with one cost added. It returns a new map rather than
// mutating, so a caller can accumulate onto a struct field in one expression.
func (t CostTotals) Add(c Cost) CostTotals {
	out := make(CostTotals, len(t)+1)
	for k, v := range t {
		out[k] = v
	}
	out[c.Currency] += c.Amount
	return out
}

// String renders the totals for display, ordered by unit so a caller can assert
// on the text. The order is case-insensitive — "credits" before "USD" reads the
// way a person would write it — with the raw string as a tiebreak so two units
// differing only in case still have a fixed order. An amount whose unit is
// unknown prints as a bare number: naming a unit the route did not give would be
// an invention.
func (t CostTotals) String() string {
	if len(t) == 0 {
		return ""
	}
	units := make([]string, 0, len(t))
	for k := range t {
		units = append(units, k)
	}
	sort.Slice(units, func(i, j int) bool {
		li, lj := strings.ToLower(units[i]), strings.ToLower(units[j])
		if li != lj {
			return li < lj
		}
		return units[i] < units[j]
	})
	parts := make([]string, 0, len(units))
	for _, unit := range units {
		amount := strconv.FormatFloat(t[unit], 'f', -1, 64)
		if unit == "" {
			parts = append(parts, amount)
			continue
		}
		parts = append(parts, amount+" "+unit)
	}
	return strings.Join(parts, ", ")
}

// ChatResponse is the LLM's reply — either text or tool calls.
type ChatResponse struct {
	Content          string
	ToolCalls        []ToolCall
	ReasoningContent string // DeepSeek thinking mode
	// ReasoningSignature is the signature the vendor attached to the reasoning
	// block. It must travel back with the text on the next step of a tool-using
	// turn, which is why the agent copies it onto the assistant message.
	ReasoningSignature string
	Usage              *Usage // provider-reported token usage; nil when the endpoint reported none
	Cost               *Cost  // provider-reported charge; nil when the endpoint reported none
	// Route and Model name the route that actually served the call, which is not
	// always the one the request was sent to: a caller may fail over to another
	// route. They let the call be priced and recorded against the route that
	// answered instead of the one that was planned. A provider that cannot name
	// itself leaves them empty, and the caller falls back to its planned route.
	Route string
	Model string
	// Sent is the generation parameter set the provider actually sent, after it
	// resolved the serving route's defaults over the request's values. The
	// record reports this rather than the request: a route default or a failover
	// can make the two differ. A provider that cannot say leaves it nil.
	Sent *SentParams
}

// Sampling is the sampling settings a caller asked for. A nil field means the
// caller left that choice to the provider; a pointer to zero is a real choice,
// not "unset".
type Sampling struct {
	Temperature *float64 `json:"temperature,omitempty"`
	Seed        *int     `json:"seed,omitempty"`
}

// SentParams is what a provider actually put on the wire for one call, after
// applying the defaults of the route that served it. The agent cannot know
// this: a route default or a failover can change the value between the request
// and the wire.
type SentParams struct {
	MaxTokens   *int     `json:"max_tokens,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
	Seed        *int     `json:"seed,omitempty"`
	// SeedSent records whether a seed was written on the wire at all. A
	// provider can accept the field and ignore its value; this says only what
	// the harness did.
	SeedSent bool `json:"seed_sent"`
}

// ToolDef describes one tool to the LLM (function calling schema).
type ToolDef struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolCall is returned when the LLM decides to invoke a tool.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // raw JSON
}

// SandboxMode names the file effects a run may perform. It is the same
// vocabulary the confinement boundary uses, so a policy value can be handed to
// it unchanged.
type SandboxMode string

const (
	// SandboxReadOnly denies writes except required sinks.
	SandboxReadOnly SandboxMode = "read-only"
	// SandboxWorkspaceWrite allows writes under the policy's roots.
	SandboxWorkspaceWrite SandboxMode = "workspace-write"
	// SandboxFullAccess applies no boundary.
	SandboxFullAccess SandboxMode = "danger-full-access"
)

// SandboxPolicy is one run's file-effect policy, decided once when the run
// starts and carried on its context.
//
// It is a value, not a reference to configuration: a run that has begun cannot
// have its mode or its writable roots changed by another run, by a later
// configuration edit, or by a grant given to a different call. Consumers
// (the path fence, the command boundary, the plan-mode guard) read it and
// nothing else; none of them re-derives a mode or a root.
type SandboxTier string

const (
	// SandboxTierNone applies no boundary at all.
	SandboxTierNone SandboxTier = "none"
	// SandboxTierKernel confines with the platform's own mechanism: Landlock on
	// Linux, Seatbelt on macOS. It bounds writes only.
	SandboxTierKernel SandboxTier = "kernel"
	// SandboxTierContainer runs commands inside a container, which is the first
	// tier that can bound reads and the network as well as writes.
	SandboxTierContainer SandboxTier = "container"
)

type SandboxPolicy struct {
	Mode SandboxMode
	// Tier is how this run's commands are isolated. It is resolved once, when
	// the run starts, so a host whose runtime disappears mid-run cannot silently
	// change what a command runs under (roadmap C6).
	Tier SandboxTier
	// ProjectRoot is the one root the single-root kernel probe can express
	// (openat2 RESOLVE_BENEATH). It is empty when no root is configured.
	ProjectRoot string
	// Roots is every directory a write may land under, canonical and
	// deduplicated. ProjectRoot is normally its first entry; other entries are
	// paths the session auto-allows, which the probe cannot cover.
	Roots []string
	// Source names where the policy came from, for reports. It is not a
	// security decision, only a way to explain one.
	Source string
}

// sandboxPolicyKey is the context key for the run's sandbox policy.
type sandboxPolicyKey struct{}

// WithSandboxPolicy returns a context carrying policy for the run that is about
// to start.
//
// It deliberately replaces any policy already there: a nested call that wants a
// wider boundary must say so explicitly with its own value, and that value
// lives no longer than the context it was attached to.
func WithSandboxPolicy(ctx context.Context, policy SandboxPolicy) context.Context {
	return context.WithValue(ctx, sandboxPolicyKey{}, policy)
}

// SandboxPolicyFrom returns the policy carried by ctx. The second result is
// false when the context has none, which is the case for a direct Agent use
// outside this binary's wiring; callers must then fall back to their own
// configuration rather than inventing a boundary.
func SandboxPolicyFrom(ctx context.Context) (SandboxPolicy, bool) {
	policy, ok := ctx.Value(sandboxPolicyKey{}).(SandboxPolicy)
	return policy, ok
}

// ResolveSandboxRoots is installed by the composition that owns the sandbox
// configuration, and answers one question: which roots are writable for this
// mode. It is a function rather than state — it returns a value that the caller
// then freezes into a SandboxPolicy, so a run's roots cannot move under it.
//
// It is a variable because the configuration lives in a package that cannot be
// imported here (the dependency runs the other way), and because tests need to
// present a configuration of their own. When it is nil, a run gets a policy
// with no writable roots.
var ResolveSandboxRoots = func(mode SandboxMode) (projectRoot string, roots []string) {
	return "", nil
}
